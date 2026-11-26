package protoncmd

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
)

// What "drafts create" and "messages reply --draft" print, in the shape of the
// pinned backend (ui/result.go).
const (
	createdJSON    = `{"action":"created","count":1,"dry_run":false,"ids":["AAAAAAAAAAAAAAAAAAAAAA=="],"kind":"draft","name":"Synthetic"}`
	replySavedJSON = `{"action":"saved","count":1,"dry_run":false,"ids":["AAAAAAAAAAAAAAAAAAAAAA=="],"kind":"draft","name":"Re: Synthetic"}`
)

var commonFlags = []string{"--output=json", "--quiet=true", "--no-input=true", "--no-log=true", "--profile=p"}

// A hostile value stays one argument after its own flag or, for an id, after the
// separator, so each argument list is exactly the expected one and nothing else.
func TestDraftValuesThatLookLikeFlagsNeverBecomeFlags(t *testing.T) {
	b := Builder{Profile: "p"}
	for _, h := range []string{"-x", "--yes", "--all", "--draft=false", "--send-at=now", "--profile=other", "-", "--", "--help", "--attach=/etc/passwd"} {
		create, err := b.DraftCreate(SendSpec{From: h, To: []string{h}, CC: []string{h}, BCC: []string{h}, Subject: h, Body: "b", Attach: []string{h}})
		if err != nil {
			t.Fatalf("%q: %v", h, err)
		}
		wantCreate := append(append([]string{"mail", "drafts", "create"}, commonFlags...),
			"--from="+h, "--to="+h, "--cc="+h, "--bcc="+h, "--subject="+h, "--body=-", "--attach="+h)
		if !slices.Equal(create.Argv, wantCreate) {
			t.Errorf("drafts create %q:\n got %q\nwant %q", h, create.Argv, wantCreate)
		}
		ref := id(strings.ReplaceAll(h, "/", "_")) // a full id holds no slash
		reply, err := b.ReplyDraft(ref, ReplySpec{From: h, Body: "b", Attach: []string{h}, Everyone: true})
		if err != nil {
			t.Fatalf("%q: %v", h, err)
		}
		wantReply := append(append([]string{"mail", "messages", "reply"}, commonFlags...),
			"--from="+h, "--body=-", "--html=false", "--attach="+h, "--everyone=true", "--draft=true", "--", ref)
		if !slices.Equal(reply.Argv, wantReply) {
			t.Errorf("reply --draft %q:\n got %q\nwant %q", h, reply.Argv, wantReply)
		}
		send, err := b.DraftSend(ref)
		if err != nil {
			t.Fatalf("%q: %v", h, err)
		}
		wantSend := append(append([]string{"mail", "drafts", "send"}, commonFlags...), "--", ref)
		if !slices.Equal(send, wantSend) {
			t.Errorf("drafts send %q:\n got %q\nwant %q", h, send, wantSend)
		}
	}
}

// What the three commands must never carry, for any values: a confirmation in
// advance, a filter, all of something, a dry run, a schedule or an expiry, a
// password for outside recipients, a format or a signature option, and --draft
// anywhere but on the reply that is a draft by it.
func TestTheDraftCommandsNeverCarryAnOptionTheServerDoesNotOffer(t *testing.T) {
	forbidden := []string{"--yes", "-y", "--all", "--dry-run", "--send-at", "--expires", "--eo-password-file", "--eo-password-hint", "--html", "--eml",
		"--attach-inline", "--no-signature", "--no-quote", "--request-receipt", "--unread", "--older-than", "--limit", "--force", "--confirm", "--detach"}
	b := Builder{}
	create, _ := b.DraftCreate(SendSpec{To: []string{"a@example.test"}, Subject: "s", Body: "b"})
	reply, _ := b.ReplyDraft(refID, ReplySpec{Body: "b"})
	send, _ := b.DraftSend(refID)
	// --html is forbidden everywhere but as --html=false, exactly once, on the reply.
	for name, argv := range map[string][]string{"drafts create": create.Argv, "drafts send": send} {
		if n := countOf(argv, "--html=false"); n != 0 {
			t.Errorf("%s has --html=false %d times: %q", name, n, argv)
		}
	}
	if n := countOf(reply.Argv, "--html=false"); n != 1 {
		t.Errorf("reply --draft has --html=false %d times, want once: %q", n, reply.Argv)
	}
	for name, argv := range map[string][]string{"drafts create": create.Argv, "reply --draft": withoutPlainText(reply.Argv), "drafts send": send} {
		for _, f := range Flags(argv) {
			if slices.Contains(forbidden, f) {
				t.Errorf("%s: %s in %q", name, f, argv)
			}
			if f == "--draft" && name != "reply --draft" {
				t.Errorf("%s: --draft in %q", name, argv)
			}
		}
	}
	if n := countOf(reply.Argv, "--draft=true"); n != 1 {
		t.Errorf("reply --draft has --draft=true %d times: %q", n, reply.Argv)
	}
	// A reply that is not a draft has no --draft, so it cannot be mistaken for one.
	plain, _ := b.Reply(refID, ReplySpec{Body: "b"})
	if slices.ContainsFunc(plain.Argv, func(a string) bool { return strings.HasPrefix(a, "--draft") }) {
		t.Errorf("a reply that sends has --draft: %q", plain.Argv)
	}
}

func countOf(argv []string, a string) int {
	n := 0
	for _, x := range argv {
		if x == a {
			n++
		}
	}
	return n
}

// Every body reaches the backend on its standard input and is absent from the
// argument list, however it looks; "drafts send" has no body and no input.
func TestTheBodyOfADraftIsOnStdinAndNeverInArgv(t *testing.T) {
	b := Builder{Profile: "p"}
	create, err := b.DraftCreate(SendSpec{To: []string{"a@example.test"}, Subject: "Hello", Body: body, Attach: []string{"/data/one.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := b.ReplyDraft(refID, ReplySpec{Body: body, Everyone: true})
	if err != nil {
		t.Fatal(err)
	}
	send, err := b.DraftSend(refID)
	if err != nil {
		t.Fatal(err)
	}
	f := fakebackend.New(t,
		fakebackend.Run{Argv: create.Argv, Stdout: createdJSON},
		fakebackend.Run{Argv: reply.Argv, Stdout: replySavedJSON},
		fakebackend.Run{Argv: send, Stdout: sentJSON},
	)
	for _, c := range []Command{create, reply, {Argv: send}} {
		if exit := run(t, f, c); exit != 0 {
			t.Fatalf("%q: exit %d", c.Argv, exit)
		}
	}
	calls := f.Calls(t)
	if len(calls) != 3 {
		t.Fatalf("%d calls", len(calls))
	}
	for i, call := range calls[:2] {
		if call.Stdin != body {
			t.Errorf("call %d: stdin %q, want the body %q", i, call.Stdin, body)
		}
		for _, a := range call.Argv {
			if strings.Contains(a, "SECRET") || strings.Contains(a, "quoted") || a == "--yes" {
				t.Errorf("call %d: the body (or a part of it) is in argv: %q", i, call.Argv)
			}
		}
		if !slices.Contains(call.Argv, "--body=-") {
			t.Errorf("call %d: the body is not asked for on stdin (--body=-): %q", i, call.Argv)
		}
	}
	if calls[2].Stdin != "" || slices.ContainsFunc(calls[2].Argv, func(a string) bool { return strings.HasPrefix(a, "--body") }) {
		t.Errorf("drafts send has a body: %q, stdin %q", calls[2].Argv, calls[2].Stdin)
	}
}

func TestDraftCommandsRefuseWhatTheBackendWouldRefuseOrCannotMean(t *testing.T) {
	b := Builder{}
	to := []string{"a@example.test"}
	for name, c := range map[string]struct {
		m   SendSpec
		err error
	}{
		"no recipient":    {SendSpec{Subject: "s", Body: "b"}, ErrNoRecipient},
		"no subject":      {SendSpec{To: to, Body: "b"}, ErrEmpty},
		"no body":         {SendSpec{To: to, Subject: "s"}, ErrEmpty},
		"an empty to":     {SendSpec{To: []string{""}, Subject: "s", Body: "b"}, ErrEmpty},
		"an empty cc":     {SendSpec{To: to, CC: []string{""}, Subject: "s", Body: "b"}, ErrEmpty},
		"an empty bcc":    {SendSpec{To: to, BCC: []string{""}, Subject: "s", Body: "b"}, ErrEmpty},
		"an empty attach": {SendSpec{To: to, Subject: "s", Body: "b", Attach: []string{""}}, ErrEmpty},
	} {
		got, err := b.DraftCreate(c.m)
		if !errors.Is(err, c.err) || got.Argv != nil || got.Stdin != "" {
			t.Errorf("drafts create, %s: %+v, %v", name, got, err)
		}
	}
	for _, m := range []SendSpec{{CC: to, Subject: "s", Body: "b"}, {BCC: to, Subject: "s", Body: "b"}} {
		if _, err := b.DraftCreate(m); err != nil {
			t.Errorf("%+v: %v", m, err)
		}
	}
	for name, c := range map[string]struct {
		ref string
		r   ReplySpec
	}{
		"no reference": {"", ReplySpec{Body: "b"}}, "no body": {refID, ReplySpec{}}, "an empty attach": {refID, ReplySpec{Body: "b", Attach: []string{""}}},
	} {
		if got, err := b.ReplyDraft(c.ref, c.r); !errors.Is(err, ErrEmpty) || got.Argv != nil || got.Stdin != "" {
			t.Errorf("reply --draft, %s: %+v, %v", name, got, err)
		}
	}
	if got, err := b.DraftSend(""); !errors.Is(err, ErrEmpty) || got != nil {
		t.Errorf("drafts send of nothing: %q, %v", got, err)
	}
}

// The message replied to and the draft to send are named by a full id, as for the
// commands of stage 2: anything else the backend would read as words to look for.
// For "drafts send" it would search the Drafts folder and send the draft that matches.
func TestAReplyDraftAndASendOfADraftTakeOnlyFullIds(t *testing.T) {
	b := Builder{}
	for _, ref := range []string{
		"Invoice", "invoice-2024", "a subject with spaces", "ID1", id1[:60], id1[:87], id1 + "A", strings.ToUpper(strings.Repeat("a", 32)), strings.Repeat("a", 21),
		strings.Repeat("a", 23), strings.Repeat("a", 33), strings.Repeat("a", 22) + "!", id1[:87] + "!=", "AAAAAAAA", "--yes", "-", "--",
	} {
		if c, err := b.ReplyDraft(ref, ReplySpec{Body: "b"}); !errors.Is(err, ErrNotID) || c.Argv != nil || c.Stdin != "" {
			t.Errorf("reply --draft to %q: %+v, %v", ref, c, err)
		}
		if argv, err := b.DraftSend(ref); !errors.Is(err, ErrNotID) || argv != nil {
			t.Errorf("drafts send %q: %q, %v", ref, argv, err)
		}
	}
	for _, ref := range []string{id1, strings.Repeat("a", 22), strings.Repeat("A-_", 7) + "A", strings.Repeat("a1", 16)} {
		if _, err := b.ReplyDraft(ref, ReplySpec{Body: "b"}); err != nil {
			t.Errorf("reply --draft to %q: %v", ref, err)
		}
		if _, err := b.DraftSend(ref); err != nil {
			t.Errorf("drafts send %q: %v", ref, err)
		}
	}
}

// A reply can be sent from an address named by its id, as it stands in the
// address_id of the message it answers: the backend takes "--from" by address or by
// id (internal/service/mail/addresses.go, matchSender), and the builder passes the
// value as it is. With no From there is no --from, so the backend works the address
// out from the message itself.
func TestAReplyIsSentFromAnAddressIdWhenOneIsGiven(t *testing.T) {
	const addressID = "AbC-_dEf0123456789abcdefGHIJKLMNOPQRSTUVWXYZ-_0123456789abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJ=="
	b := Builder{Profile: "p"}
	for name, build := range map[string]func(string, ReplySpec) (Command, error){"reply": b.Reply, "reply --draft": b.ReplyDraft} {
		with, err := build(refID, ReplySpec{From: addressID, Body: "b"})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if n := countOf(with.Argv, "--from="+addressID); n != 1 {
			t.Errorf("%s: --from=<address id> %d times: %q", name, n, with.Argv)
		}
		without, _ := build(refID, ReplySpec{Body: "b"})
		for _, a := range without.Argv {
			if strings.HasPrefix(a, "--from") {
				t.Errorf("%s: %s with no From given: %q", name, a, without.Argv)
			}
		}
		for _, c := range []Command{with, without} {
			if n := countOf(c.Argv, "--html=false"); n != 1 {
				t.Errorf("%s: --html=false %d times, want once: %q", name, n, c.Argv)
			}
		}
	}
}
