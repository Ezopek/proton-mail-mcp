package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/protonerr"
)

// account is what a stage-4 run needs of the address list: the addresses of the
// profile that are enabled (status 1), by id and by email, and which of them can send.
type account struct {
	emailByID map[string]string
	canSend   map[string]bool // by id
	emails    map[string]bool // lower case
}

// addressesOf reads the address list. It refuses an answer with no addresses array.
func addressesOf(list json.RawMessage) (account, error) {
	var l struct {
		Addresses []struct {
			ID     string `json:"id"`
			Email  string `json:"email"`
			Status int    `json:"status"`
			Send   int    `json:"send"`
		} `json:"addresses"`
	}
	if err := json.Unmarshal(list, &l); err != nil || l.Addresses == nil {
		return account{}, errors.New("the address list has no addresses array; nothing was sent")
	}
	a := account{emailByID: map[string]string{}, canSend: map[string]bool{}, emails: map[string]bool{}}
	for _, x := range l.Addresses {
		if x.ID == "" || x.Email == "" || x.Status != 1 {
			continue
		}
		a.emailByID[x.ID] = x.Email
		a.canSend[x.ID] = x.Send == 1
		a.emails[strings.ToLower(x.Email)] = true
	}
	if len(a.emails) == 0 {
		return account{}, errors.New("the profile has no enabled address; nothing was sent")
	}
	return a, nil
}

// party is one name and address of a message, as "messages get" prints them.
type party struct {
	Address string `json:"Address"`
}

// readMessage is what a stage-4 or a stage-6 run reads of a message: who it is from
// and to, and the address it arrived on or was made on.
type readMessage struct {
	ID        string  `json:"id"`
	From      party   `json:"from"`
	To        []party `json:"to"`
	CC        []party `json:"cc"`
	BCC       []party `json:"bcc"`
	AddressID string  `json:"address_id"`

	// What a stage-6 run reads of a draft besides that: its conversation, subject and
	// body, and its attachments.
	ConversationID string `json:"conversation_id"`
	Subject        string `json:"subject"`
	Body           string `json:"body"`
	Attachments    []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Disposition string `json:"disposition"`
	} `json:"attachments"`
}

// read runs "messages get" of one message and returns what it says.
func (r *recorder) readMessage(ctx context.Context, id string) (readMessage, error) {
	get, err := r.b.Get(id)
	if err != nil {
		return readMessage{}, err
	}
	out, err := r.run(ctx, get, true)
	if err != nil {
		return readMessage{}, err
	}
	var m readMessage
	if err := json.Unmarshal(out, &m); err != nil || m.ID != id || m.From.Address == "" {
		return readMessage{}, fmt.Errorf("the read of %s is not that message with a sender; nothing was sent", id)
	}
	return m, nil
}

// recipients are all the addresses a message is to go to.
func (m readMessage) recipients() []string {
	var out []string
	for _, group := range [][]party{m.To, m.CC, m.BCC} {
		for _, p := range group {
			out = append(out, p.Address)
		}
	}
	return out
}

// stageFour is the recording of the whole path the send and reply tools take. It
// needs a received message, named by --parent, that was sent from one address and
// asks for answers to go to another of the profile's own (a Reply-To that is not
// its sender): the run does not read that header, which "messages get" does not
// print, but what it shows, the recipient of the reply draft.
//
// It reads the profile's addresses and the parent, and makes three drafts before
// it sends anything: a reply draft with no sender given, a reply draft from the
// address the parent arrived on (--from=<its address id>), and a plain draft to
// the profile's own address. It reads all three drafts. Only when the drafts show
// that every one of them is to the profile's own addresses and no reply goes to the
// sender of the parent, and that each reply is from the address of the parent, does
// it send them, one after the other, with "drafts send". It acts only on the parent
// and on the drafts it made, by the ids its own runs printed. docs/recording.md
// says what it leaves behind.
//
// With a second parent (PlusParent), a message that arrived on a "+tag" form of one
// of the profile's addresses, it makes, reads and sends a fourth draft: a reply to
// it from its address id. A reply that names no sender leaves the backend from the
// "+tag" form (the X-Original-To of the parent) and one that names the address id
// from the address itself; nothing is sent unless the read of that draft shows the
// address and not the "+tag" form.
func (r *recorder) stageFour(ctx context.Context) error {
	subject, err := r.subject()
	if err != nil {
		return err
	}
	replyA, err := r.b.ReplyDraft(r.cfg.Parent, protoncmd.ReplySpec{Body: replyBody})
	if err != nil {
		return err
	}
	if r.cfg.PlusParent != "" { // an id that is not a full one is refused before anything runs
		if _, err := r.b.ReplyDraft(r.cfg.PlusParent, protoncmd.ReplySpec{Body: replyBody}); err != nil {
			return err
		}
	}
	list, err := r.run(ctx, r.b.Addresses(), true)
	if err != nil {
		return err
	}
	acct, err := addressesOf(list)
	if err != nil {
		return err
	}
	parent, parentEmail, err := r.replyParent(ctx, r.cfg.Parent, acct)
	if err != nil {
		return err
	}
	var plus readMessage
	var plusEmail string
	if r.cfg.PlusParent != "" {
		if plus, plusEmail, err = r.replyParent(ctx, r.cfg.PlusParent, acct); err != nil {
			return err
		}
		if !slices.ContainsFunc(plus.To, func(p party) bool { return isPlusFormOf(p.Address, plusEmail) }) {
			return errors.New("the plus-alias message to reply to did not arrive on a +tag form of the address it carries the id of; nothing was sent")
		}
	}

	// The drafts, all of them before anything is sent.
	drafts := make([]string, 3, 4)
	made := func(i int, c protoncmd.Command, parse parser) error {
		res, err := r.runResult(ctx, c, parse)
		if err != nil {
			return err
		}
		drafts[i] = res.IDs[0]
		return nil
	}
	if err := made(0, replyA, protonerr.ParseDraftSaved); err != nil {
		return err
	}
	replyB, err := r.b.ReplyDraft(r.cfg.Parent, protoncmd.ReplySpec{From: parent.AddressID, Body: replyBody})
	if err != nil {
		return err
	}
	if err := made(1, replyB, protonerr.ParseDraftSaved); err != nil {
		return err
	}
	plain, err := r.b.DraftCreate(protoncmd.SendSpec{To: []string{parentEmail}, Subject: subject + " draft", Body: draftBody})
	if err != nil {
		return err
	}
	if err := made(2, plain, protonerr.ParseDraftCreated); err != nil {
		return err
	}
	if r.cfg.PlusParent != "" {
		replyD, err := r.b.ReplyDraft(r.cfg.PlusParent, protoncmd.ReplySpec{From: plus.AddressID, Body: replyBody})
		if err != nil {
			return err
		}
		drafts = append(drafts, "")
		if err := made(3, replyD, protonerr.ParseDraftSaved); err != nil {
			return err
		}
	}

	// What the drafts say, read before any of them is sent.
	for i := range drafts {
		d, err := r.readMessage(ctx, drafts[i])
		if err != nil {
			return err
		}
		switch i {
		case 0:
			err = checkReply("the reply with no sender given", d, parentEmail, acct)
		case 1:
			err = checkReply("the reply from the address id of the parent", d, parentEmail, acct)
		case 2:
			err = checkOwnRecipients("the plain draft", d, acct)
		default:
			err = checkReply("the reply from the address id of the plus-alias parent (it must be the address, not the +tag form)", d, plusEmail, acct)
		}
		if err != nil {
			return err
		}
	}

	for _, id := range drafts {
		argv, err := r.b.DraftSend(id)
		if err != nil {
			return err
		}
		out, err := r.runWith(ctx, argv, "", true, func(code int, stdout, stderr []byte) error {
			_, err := protonerr.ParseSendDraft(code, stdout, stderr, id)
			return err
		})
		if err != nil {
			return err
		}
		if _, err := protonerr.ParseSendDraft(0, out, nil, id); err != nil {
			return err
		}
	}
	return nil
}

// checkReply stops the run, before anything is sent, unless the reply draft d is to
// the profile's own addresses and to no one else, and from the address the parent
// arrived on. The parent is not from an own address (checked before), so a draft that
// passes is not to its sender: where the parent asked for answers to go is an own
// address of the profile. A parent with no Reply-To of its own is answered to its
// sender, which fails here.
func checkReply(what string, d readMessage, parentEmail string, acct account) error {
	if err := checkOwnRecipients(what, d, acct); err != nil {
		return err
	}
	if !strings.EqualFold(d.From.Address, parentEmail) {
		return fmt.Errorf("%s is not from the address the message it answers arrived on; nothing was sent", what)
	}
	return nil
}

// checkOwnRecipients stops the run, before anything is sent, unless the draft d has
// a recipient and is to the profile's own addresses and to no one else.
func checkOwnRecipients(what string, d readMessage, acct account) error {
	if len(d.To) == 0 {
		return fmt.Errorf("%s has no recipient; nothing was sent", what)
	}
	for _, a := range d.recipients() {
		if !acct.emails[strings.ToLower(a)] {
			return fmt.Errorf("%s is to an address that is not one of the profile's own (a message with no Reply-To of its own is answered to its sender); nothing was sent", what)
		}
	}
	return nil
}

// replyParent reads a message to reply to and stops, before anything is made,
// unless it is from outside the profile and carries the id of an enabled address of
// the profile that can send. It returns the message and that address.
func (r *recorder) replyParent(ctx context.Context, id string, acct account) (readMessage, string, error) {
	m, err := r.readMessage(ctx, id)
	if err != nil {
		return readMessage{}, "", err
	}
	if acct.emails[strings.ToLower(m.From.Address)] {
		return readMessage{}, "", errors.New("the message to reply to is from one of the profile's own addresses, so a reply to it goes to its recipients and not to a Reply-To; nothing was sent")
	}
	email, ok := acct.emailByID[m.AddressID]
	if !ok || !acct.canSend[m.AddressID] {
		return readMessage{}, "", errors.New("the message to reply to carries no address id of an enabled address of the profile that can send; nothing was sent")
	}
	return m, email, nil
}

// isPlusFormOf reports whether addr is base with a "+tag" in its local part
// ("me+tag@x" of "me@x").
func isPlusFormOf(addr, base string) bool {
	at, baseAt := strings.LastIndex(addr, "@"), strings.LastIndex(base, "@")
	if at < 0 || baseAt < 0 || !strings.EqualFold(addr[at:], base[baseAt:]) {
		return false
	}
	local, baseLocal := addr[:at], base[:baseAt]
	return len(local) > len(baseLocal)+1 && strings.EqualFold(local[:len(baseLocal)+1], baseLocal+"+")
}
