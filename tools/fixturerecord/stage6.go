package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/protonerr"
)

// editedBody is the text a stage-6 run puts into a reply draft in place of its body.
const editedBody = "Synthetic edited reply of a recording run."

// secondAddress is an address of the profile's own that is not first: another
// enabled address when the profile has one (the first in alphabetical order), and
// otherwise the "+tag" form of first, which is delivered to the same mailbox.
func secondAddress(acct account, first string) string {
	var others []string
	for e := range acct.emails {
		if !strings.EqualFold(e, first) {
			others = append(others, e)
		}
	}
	if len(others) > 0 {
		slices.Sort(others)
		return others[0]
	}
	at := strings.LastIndex(first, "@")
	return first[:at] + "+fixturerecord" + first[at:]
}

// stageSix is the recording of the change of a saved draft and of the option that
// leaves the signature out, on a test account. It sends nothing: no draft is sent
// and no message goes out, so it can only leave drafts in the account's Drafts
// folder. It needs a received message, named by --parent, of the kind stage 4 needs
// (from outside, with a Reply-To that is one of the profile's own addresses), and an
// address with a signature set in the mail app.
//
// In order: the profile's addresses; the parent. A reply draft to the parent, read
// at once and stopped on unless it is to the profile's own addresses and from the
// address of the parent; a second reply draft from the address id of the parent, made with the option that
// leaves the signature out (the shape differs, so that both are recorded); its update
// of the body alone and its read, which must show the same conversation as the
// parent's, the same subject, and the recipients of the first reply draft; then its
// update of the subject alone and its read, after which the run says whether the draft
// is still in the conversation and goes on whatever the answer is. A draft made with the option
// that leaves the signature out, and read; a draft made without it, and read, which
// must hold more than the first (the signature) or the run stops: with no signature
// to leave out the recording would show nothing. A draft to an own address whose
// recipient list is updated to another own address and read, which must hold that
// address and no other. A draft to which an attachment is added by update, and read; a
// draft made with an attachment from which it is removed by update, with --detach, and
// read.
//
// Every command that needs no id is built before the first change, so that a value
// the builders refuse stops the run while the account is untouched. It acts only on
// the drafts it made, by the ids its own runs printed, and on the parent, which it
// only reads and replies to as a draft. docs/recording.md says what it leaves behind.
func (r *recorder) stageSix(ctx context.Context) error {
	subject, err := r.subject()
	if err != nil {
		return err
	}
	// A parent that is not a full id is refused before anything runs.
	replyOne, err := r.b.ReplyDraft(r.cfg.Parent, protoncmd.ReplySpec{Body: replyBody})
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
	first, err := ownAddress(list)
	if err != nil {
		return err
	}
	second := secondAddress(acct, first)
	parent, parentEmail, err := r.replyParent(ctx, r.cfg.Parent, acct)
	if err != nil {
		return err
	}
	if parent.ConversationID == "" {
		return errors.New("the message to reply to shows no conversation_id, so a thread cannot be recorded; nothing was made")
	}
	attachment, cleanup, err := r.attachmentFile("proton-recording-stage6-")
	if err != nil {
		return err
	}
	defer cleanup()

	editedSubject := subject + " reply, edited"
	create := func(tag string, noSignature bool, attach ...string) (protoncmd.Command, error) {
		return r.b.DraftCreate(protoncmd.SendSpec{To: []string{first}, Subject: subject + " " + tag, Body: draftBody, Attach: attach, NoSignature: noSignature})
	}
	// The commands that need no id; the updates are built again with the real id.
	replyTwo, err := r.b.ReplyDraft(r.cfg.Parent, protoncmd.ReplySpec{From: parent.AddressID, Body: replyBody, NoSignature: true})
	if err != nil {
		return err
	}
	var plain, signed, recipients, attach, detach protoncmd.Command
	for _, c := range []struct {
		to   *protoncmd.Command
		tag  string
		sign bool
		file []string
	}{
		{&plain, "no signature", true, nil}, {&signed, "signature", false, nil}, {&recipients, "recipients", true, nil},
		{&attach, "attach", true, nil}, {&detach, "detach", true, []string{attachment}},
	} {
		if *c.to, err = create(c.tag, c.sign, c.file...); err != nil {
			return err
		}
	}
	updates := map[string]protoncmd.UpdateSpec{
		"the body":       {Body: editedBody},
		"the subject":    {Subject: editedSubject},
		"the recipients": {To: []string{second}},
		"the attachment": {Attach: []string{attachment}},
		"the detach":     {Detach: []string{attachmentName}},
	}
	for what, u := range updates {
		if _, err := r.b.DraftUpdate(offlineID("OfflineDraft"), u); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
	}

	// The first reply draft: where it goes is checked before anything else is made.
	d1, err := r.madeDraft(ctx, replyOne, protonerr.ParseDraftSaved)
	if err != nil {
		return err
	}
	read1, err := r.readMessage(ctx, d1)
	if err != nil {
		return err
	}
	if err := checkReply("the reply draft", read1, parentEmail, acct); err != nil {
		return err
	}
	if read1.ConversationID != parent.ConversationID {
		return errors.New("the reply draft is not in the conversation of the message it answers; nothing more was made")
	}

	// The second, and the update of its body alone.
	d2, err := r.madeDraft(ctx, replyTwo, protonerr.ParseDraftSaved)
	if err != nil {
		return err
	}
	if err := r.updateDraft(ctx, d2, updates["the body"]); err != nil {
		return err
	}
	read2, err := r.readMessage(ctx, d2)
	if err != nil {
		return err
	}
	if err := checkReply("the reply draft after the update of its body", read2, parentEmail, acct); err != nil {
		return err
	}
	if read2.ConversationID != parent.ConversationID {
		return errors.New("the reply draft is no longer in the conversation of the message it answers after the update of its body; nothing more was made")
	}
	if read2.Subject != read1.Subject {
		return errors.New("the update of the body of the reply draft changed its subject; nothing more was made")
	}
	if !sameAddresses(read2.recipients(), read1.recipients()...) {
		return errors.New("the update of the body of the reply draft changed its recipients; nothing more was made")
	}

	// Then the update of its subject alone. Whether the draft stays in the thread is
	// reported, not required: the run goes on either way.
	if err := r.updateDraft(ctx, d2, updates["the subject"]); err != nil {
		return err
	}
	read3, err := r.readMessage(ctx, d2)
	if err != nil {
		return err
	}
	if read3.Subject != editedSubject {
		return errors.New("the update of the subject of the reply draft did not change its subject; nothing more was made")
	}
	still := "no"
	if read3.ConversationID == parent.ConversationID {
		still = "yes"
	}
	_, _ = fmt.Fprintf(r.cfg.Progress, "still in the thread: %s\n", still)

	// The option that leaves the signature out: a draft without it holds more than the
	// draft with it, the signature.
	n, err := r.madeDraft(ctx, plain, protonerr.ParseDraftCreated)
	if err != nil {
		return err
	}
	readN, err := r.readMessage(ctx, n)
	if err != nil {
		return err
	}
	if strings.TrimSpace(readN.Body) != draftBody {
		return errors.New("the draft made with the option that leaves the signature out holds more than its body; nothing more was made")
	}
	s, err := r.madeDraft(ctx, signed, protonerr.ParseDraftCreated)
	if err != nil {
		return err
	}
	readS, err := r.readMessage(ctx, s)
	if err != nil {
		return err
	}
	if got := strings.TrimSpace(readS.Body); !strings.HasPrefix(got, draftBody) || len(got) == len(draftBody) {
		return errors.New("the draft made without the option holds no signature, so this recording would not show what the option does: set a signature for the address in the mail app and run again; nothing more was made")
	}

	// A recipient list is replaced as a whole.
	rd, err := r.madeDraft(ctx, recipients, protonerr.ParseDraftCreated)
	if err != nil {
		return err
	}
	if err := r.updateDraft(ctx, rd, updates["the recipients"]); err != nil {
		return err
	}
	readR, err := r.readMessage(ctx, rd)
	if err != nil {
		return err
	}
	if !sameAddresses(readR.recipients(), second) || len(readR.To) != 1 {
		return errors.New("the update of the recipients did not leave the one address that was given as the whole list; nothing more was made")
	}

	// An attachment is added by an update and removed by one.
	ad, err := r.madeDraft(ctx, attach, protonerr.ParseDraftCreated)
	if err != nil {
		return err
	}
	if err := r.updateDraft(ctx, ad, updates["the attachment"]); err != nil {
		return err
	}
	readA, err := r.readMessage(ctx, ad)
	if err != nil {
		return err
	}
	if len(readA.Attachments) != 1 || readA.Attachments[0].Name != attachmentName {
		return errors.New("the update that adds an attachment did not leave exactly it on the draft; nothing more was made")
	}
	dd, err := r.madeDraft(ctx, detach, protonerr.ParseDraftCreated)
	if err != nil {
		return err
	}
	if err := r.updateDraft(ctx, dd, updates["the detach"]); err != nil {
		return err
	}
	readD, err := r.readMessage(ctx, dd)
	if err != nil {
		return err
	}
	if len(readD.Attachments) != 0 {
		return errors.New("the update that removes an attachment left one on the draft; nothing more was made")
	}
	_, _ = fmt.Fprintf(r.cfg.Progress, "left in Drafts: two reply drafts to the message that was named (the second with the subject %q), and five drafts with the subject %q followed by \" no signature\", \" signature\", \" recipients\", \" attach\" and \" detach\"\n", editedSubject, subject)
	return nil
}

// madeDraft runs a command that saves a draft and returns the id it printed.
func (r *recorder) madeDraft(ctx context.Context, c protoncmd.Command, parse parser) (string, error) {
	res, err := r.runResult(ctx, c, parse)
	if err != nil {
		return "", err
	}
	return res.IDs[0], nil
}

// updateDraft runs "drafts update" of the draft id and stops unless it printed the
// result "updated" for that very draft: an update keeps the id of the draft.
func (r *recorder) updateDraft(ctx context.Context, id string, u protoncmd.UpdateSpec) error {
	c, err := r.b.DraftUpdate(id, u)
	if err != nil {
		return err
	}
	res, err := r.runResult(ctx, c, func(code int, stdout, stderr []byte) (protonerr.Result, error) {
		return protonerr.ParseResult(code, stdout, stderr, "updated")
	})
	if err != nil {
		return err
	}
	if res.Kind != "draft" || res.Count != 1 || !slices.Equal(res.IDs, []string{id}) {
		return fmt.Errorf("%s did not name the one draft it was given; nothing was kept", strings.Join(commandWords(c.Argv), " "))
	}
	return nil
}

// sameAddresses reports whether got and want are the same addresses, ignoring case
// and order.
func sameAddresses(got []string, want ...string) bool {
	lower := func(in []string) []string {
		out := make([]string, len(in))
		for i, a := range in {
			out[i] = strings.ToLower(a)
		}
		slices.Sort(out)
		return out
	}
	return slices.Equal(lower(got), lower(want))
}
