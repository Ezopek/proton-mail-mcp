package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// readMessage is what a stage-4 run reads of a message: who it is from and to, the
// address it arrived on or was made on, and its conversation.
type readMessage struct {
	ID        string  `json:"id"`
	From      party   `json:"from"`
	To        []party `json:"to"`
	CC        []party `json:"cc"`
	BCC       []party `json:"bcc"`
	AddressID string  `json:"address_id"`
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
// the profile's own address. It reads both reply drafts. Only when the drafts show
// that every one of them is to the profile's own addresses and no reply goes to the
// sender of the parent, and that each reply is from the address of the parent, does
// it send them, one after the other, with "drafts send". It acts only on the parent
// and on the drafts it made, by the ids its own runs printed. docs/recording.md
// says what it leaves behind.
func (r *recorder) stageFour(ctx context.Context) error {
	subject, err := r.subject()
	if err != nil {
		return err
	}
	replyA, err := r.b.ReplyDraft(r.cfg.Parent, protoncmd.ReplySpec{Body: replyBody})
	if err != nil {
		return err
	}
	list, err := r.run(ctx, r.b.Addresses(), true)
	if err != nil {
		return err
	}
	acct, err := addressesOf(list)
	if err != nil {
		return err
	}
	parent, err := r.readMessage(ctx, r.cfg.Parent)
	if err != nil {
		return err
	}
	if acct.emails[strings.ToLower(parent.From.Address)] {
		return errors.New("the message to reply to is from one of the profile's own addresses, so a reply to it goes to its recipients and not to a Reply-To; nothing was sent")
	}
	parentEmail, ok := acct.emailByID[parent.AddressID]
	if !ok || !acct.canSend[parent.AddressID] {
		return errors.New("the message to reply to carries no address id of an enabled address of the profile that can send; nothing was sent")
	}

	// The drafts, all of them before anything is sent.
	var drafts [3]string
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

	// What the two reply drafts say, read before any of them is sent.
	for i, what := range []string{"the reply with no sender given", "the reply from the address id of the parent"} {
		d, err := r.readMessage(ctx, drafts[i])
		if err != nil {
			return err
		}
		if err := checkReply(what, d, parentEmail, acct); err != nil {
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
	if len(d.To) == 0 {
		return fmt.Errorf("%s has no recipient; nothing was sent", what)
	}
	for _, a := range d.recipients() {
		if !acct.emails[strings.ToLower(a)] {
			return fmt.Errorf("%s is to an address that is not one of the profile's own (a message with no Reply-To of its own is answered to its sender); nothing was sent", what)
		}
	}
	if !strings.EqualFold(d.From.Address, parentEmail) {
		return fmt.Errorf("%s is not from the address the message it answers arrived on; nothing was sent", what)
	}
	return nil
}
