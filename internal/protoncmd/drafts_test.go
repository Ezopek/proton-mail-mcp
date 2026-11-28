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
// password for outside recipients, a format option, and --draft anywhere but on
// the reply that is a draft by it. The signature option is the one addition of stage
// 6: it is on the two commands that save a draft, only when asked for, and on nothing
// else; --detach is on drafts update alone.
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

// The one option stage 6 adds to the two commands that save a draft is --no-signature,
// spelt --no-signature=true and passed only when asked for. Without it the argument
// lists are the ones stage 3 recorded, and the two commands that send never carry it.
func TestNoSignatureIsOnTheTwoDraftSavesWhenAskedForAndOnNothingElse(t *testing.T) {
	b := Builder{Profile: "p"}
	to := []string{"a@example.test"}
	create, _ := b.DraftCreate(SendSpec{To: to, Subject: "s", Body: "b", Attach: []string{"/x"}})
	createNo, err := b.DraftCreate(SendSpec{To: to, Subject: "s", Body: "b", Attach: []string{"/x"}, NoSignature: true})
	if err != nil {
		t.Fatal(err)
	}
	reply, _ := b.ReplyDraft(refID, ReplySpec{Body: "b", Everyone: true})
	replyNo, err := b.ReplyDraft(refID, ReplySpec{Body: "b", Everyone: true, NoSignature: true})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(createNo.Argv, append(slices.Clone(create.Argv), "--no-signature=true")) || createNo.Stdin != "b" {
		t.Errorf("drafts create with no signature: %q", createNo.Argv)
	}
	// On a reply the flag goes before --draft=true and the separator.
	wantReply := slices.Insert(slices.Clone(reply.Argv), slices.Index(reply.Argv, "--draft=true"), "--no-signature=true")
	if !slices.Equal(replyNo.Argv, wantReply) {
		t.Errorf("reply --draft with no signature:\n got %q\nwant %q", replyNo.Argv, wantReply)
	}
	for name, argv := range map[string][]string{"drafts create": create.Argv, "reply --draft": reply.Argv} {
		if slices.ContainsFunc(argv, func(a string) bool { return strings.HasPrefix(a, "--no-signature") }) {
			t.Errorf("%s has --no-signature without being asked: %q", name, argv)
		}
	}
	// A message that is sent refuses the option, whatever else is in the spec, and builds nothing.
	if got, err := b.Send(SendSpec{To: to, Subject: "s", Body: "b", NoSignature: true}); !errors.Is(err, ErrNoSignatureOnSend) || got.Argv != nil || got.Stdin != "" {
		t.Errorf("send with no signature: %+v, %v", got, err)
	}
	if got, err := b.Reply(refID, ReplySpec{Body: "b", NoSignature: true}); !errors.Is(err, ErrNoSignatureOnSend) || got.Argv != nil || got.Stdin != "" {
		t.Errorf("reply with no signature: %+v, %v", got, err)
	}
	send, _ := b.Send(SendSpec{To: to, Subject: "s", Body: "b"})
	plain, _ := b.Reply(refID, ReplySpec{Body: "b"})
	for name, argv := range map[string][]string{"send": send.Argv, "reply": plain.Argv} {
		if slices.ContainsFunc(argv, func(a string) bool { return strings.HasPrefix(a, "--no-signature") }) {
			t.Errorf("%s has --no-signature: %q", name, argv)
		}
	}
	if n := countOf(replyNo.Argv, "--html=false"); n != 1 {
		t.Errorf("reply --draft with no signature has --html=false %d times, want once: %q", n, replyNo.Argv)
	}
}

// An update passes exactly the flags of the fields it is given, one field at a time,
// so that a field that is not given cannot reach the backend and replace what the
// draft has.
func TestDraftUpdatePassesOnlyTheFieldsItIsGiven(t *testing.T) {
	b := Builder{Profile: "p"}
	head := append([]string{"mail", "drafts", "update"}, commonFlags...)
	for name, c := range map[string]struct {
		u     UpdateSpec
		flags []string
		stdin string
	}{
		"from":    {UpdateSpec{From: "me@example.test"}, []string{"--from=me@example.test"}, ""},
		"subject": {UpdateSpec{Subject: "New"}, []string{"--subject=New"}, ""},
		"body":    {UpdateSpec{Body: "New text"}, []string{"--body=-", "--html=false"}, "New text"},
		"to":      {UpdateSpec{To: []string{"a@example.test", "b@example.test"}}, []string{"--to=a@example.test", "--to=b@example.test"}, ""},
		"cc":      {UpdateSpec{CC: []string{"c@example.test"}}, []string{"--cc=c@example.test"}, ""},
		"bcc":     {UpdateSpec{BCC: []string{"d@example.test"}}, []string{"--bcc=d@example.test"}, ""},
		"attach":  {UpdateSpec{Attach: []string{"/data/one.txt", "two.txt"}}, []string{"--attach=/data/one.txt", "--attach=two.txt"}, ""},
		"detach":  {UpdateSpec{Detach: []string{"one.txt", id2}}, []string{"--detach=one.txt", "--detach=" + id2}, ""},
		"all of them": {UpdateSpec{From: "f", Subject: "s", Body: "b", To: []string{"t"}, CC: []string{"c"}, BCC: []string{"d"}, Attach: []string{"a"}, Detach: []string{"x"}, NoSignature: true},
			[]string{"--from=f", "--to=t", "--cc=c", "--bcc=d", "--subject=s", "--body=-", "--html=false", "--attach=a", "--detach=x", "--no-signature=true"}, "b"},
	} {
		got, err := b.DraftUpdate(id1, c.u)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want := append(append(slices.Clone(head), c.flags...), "--", id1)
		if !slices.Equal(got.Argv, want) || got.Stdin != c.stdin {
			t.Errorf("%s:\n got %q (stdin %q)\nwant %q (stdin %q)", name, got.Argv, got.Stdin, want, c.stdin)
		}
	}
	// No --html unless there is a body: a change of the subject must not switch a draft to
	// another format, and a body that is passed is plain text (docs/decisions.md).
	for _, u := range []UpdateSpec{{Subject: "s"}, {To: []string{"a"}}, {Attach: []string{"a"}}, {Detach: []string{"a"}}, {From: "a"}} {
		got, _ := b.DraftUpdate(id1, u)
		if slices.ContainsFunc(got.Argv, func(a string) bool { return strings.HasPrefix(a, "--html") || strings.HasPrefix(a, "--body") }) {
			t.Errorf("%+v: a format or a body flag in %q", u, got.Argv)
		}
	}
	// No flag that the update does not offer, in the one with every field.
	all, _ := b.DraftUpdate(id1, UpdateSpec{From: "f", Subject: "s", Body: "b", To: []string{"t"}, CC: []string{"c"}, BCC: []string{"d"}, Attach: []string{"a"}, Detach: []string{"x"}, NoSignature: true})
	allowed := []string{"--output", "--quiet", "--no-input", "--no-log", "--profile", "--from", "--to", "--cc", "--bcc", "--subject", "--body", "--html", "--attach", "--detach", "--no-signature"}
	for _, f := range Flags(all.Argv) {
		if !slices.Contains(allowed, f) {
			t.Errorf("drafts update carries %s: %q", f, all.Argv)
		}
	}
}

// Two lists that are given are a change, whichever two they are: the check that an
// update names something adds the lengths of the five lists up.
func TestDraftUpdateWithAnyTwoListsIsAChange(t *testing.T) {
	one := []string{"x"}
	for name, u := range map[string]UpdateSpec{
		"to and cc": {To: one, CC: one}, "cc and bcc": {CC: one, BCC: one}, "bcc and attach": {BCC: one, Attach: one},
		"attach and detach": {Attach: one, Detach: one}, "to and detach": {To: one, Detach: one}, "every list": {To: one, CC: one, BCC: one, Attach: one, Detach: one},
	} {
		if got, err := (Builder{}).DraftUpdate(id1, u); err != nil || got.Argv == nil {
			t.Errorf("%s: %q, %v", name, got.Argv, err)
		}
	}
}

// NoSignature alone is not a change: the pinned backend ignores it on an update, so an
// update that names nothing else would do nothing, and is refused like any other.
func TestDraftUpdateRefusesWhatChangesNothingOrCannotMean(t *testing.T) {
	b := Builder{}
	for name, c := range map[string]struct {
		id  string
		u   UpdateSpec
		err error
	}{
		"nothing":                   {id1, UpdateSpec{}, ErrNoChange},
		"empty lists":               {id1, UpdateSpec{To: []string{}, CC: []string{}, Attach: []string{}}, ErrNoChange},
		"no signature and nothing":  {id1, UpdateSpec{NoSignature: true}, ErrNoChange},
		"an empty id":               {"", UpdateSpec{Subject: "s"}, ErrEmpty},
		"words and not an id":       {"Report", UpdateSpec{Subject: "s"}, ErrNotID},
		"a flag and not an id":      {"--yes", UpdateSpec{Subject: "s"}, ErrNotID},
		"an empty to":               {id1, UpdateSpec{To: []string{""}}, ErrEmpty},
		"an empty cc":               {id1, UpdateSpec{CC: []string{"a", ""}}, ErrEmpty},
		"an empty bcc":              {id1, UpdateSpec{BCC: []string{""}}, ErrEmpty},
		"an empty attach":           {id1, UpdateSpec{Attach: []string{""}}, ErrEmpty},
		"an empty detach":           {id1, UpdateSpec{Detach: []string{""}}, ErrEmpty},
		"a short id":                {id1[:60], UpdateSpec{Subject: "s"}, ErrNotID},
		"an id with a blank behind": {id1 + " ", UpdateSpec{Subject: "s"}, ErrNotID},
	} {
		got, err := b.DraftUpdate(c.id, c.u)
		if !errors.Is(err, c.err) || got.Argv != nil || got.Stdin != "" {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

// A value that looks like a flag stays one argument after its own flag, the id one
// argument after the separator, and the body is on standard input and never in argv.
func TestDraftUpdateValuesThatLookLikeFlagsNeverBecomeFlags(t *testing.T) {
	b := Builder{Profile: "p"}
	for _, h := range []string{"-x", "--yes", "--all", "--draft=false", "--send-at=now", "--profile=other", "-", "--", "--help", "--attach=/etc/passwd", "--no-signature=false"} {
		got, err := b.DraftUpdate(id(strings.ReplaceAll(h, "/", "_")), UpdateSpec{From: h, To: []string{h}, CC: []string{h}, BCC: []string{h}, Subject: h, Body: h, Attach: []string{h}, Detach: []string{h}})
		if err != nil {
			t.Fatalf("%q: %v", h, err)
		}
		ref := id(strings.ReplaceAll(h, "/", "_"))
		want := append(append([]string{"mail", "drafts", "update"}, commonFlags...),
			"--from="+h, "--to="+h, "--cc="+h, "--bcc="+h, "--subject="+h, "--body=-", "--html=false", "--attach="+h, "--detach="+h, "--", ref)
		if !slices.Equal(got.Argv, want) || got.Stdin != h {
			t.Errorf("%q:\n got %q\nwant %q", h, got.Argv, want)
		}
	}
}

// The body of an update reaches the backend on its standard input and is absent from
// the argument list; an update with no body has no input.
func TestTheBodyOfAnUpdateIsOnStdinAndNeverInArgv(t *testing.T) {
	b := Builder{Profile: "p"}
	withBody, err := b.DraftUpdate(id1, UpdateSpec{Body: body, Subject: "s"})
	if err != nil {
		t.Fatal(err)
	}
	noBody, err := b.DraftUpdate(id1, UpdateSpec{Subject: "s"})
	if err != nil {
		t.Fatal(err)
	}
	updatedJSON := `{"action":"updated","count":1,"dry_run":false,"ids":["` + id1 + `"],"kind":"draft","name":"s"}`
	f := fakebackend.New(t,
		fakebackend.Run{Argv: withBody.Argv, Stdout: updatedJSON},
		fakebackend.Run{Argv: noBody.Argv, Stdout: updatedJSON},
	)
	for _, c := range []Command{withBody, noBody} {
		if exit := run(t, f, c); exit != 0 {
			t.Fatalf("%q: exit %d", c.Argv, exit)
		}
	}
	calls := f.Calls(t)
	if len(calls) != 2 || calls[0].Stdin != body || calls[1].Stdin != "" {
		t.Fatalf("calls: %+v", calls)
	}
	for _, a := range calls[0].Argv {
		if strings.Contains(a, "SECRET") || strings.Contains(a, "quoted") {
			t.Errorf("the body (or a part of it) is in argv: %q", calls[0].Argv)
		}
	}
	if !slices.Contains(calls[0].Argv, "--body=-") || slices.ContainsFunc(calls[1].Argv, func(a string) bool { return strings.HasPrefix(a, "--body") }) {
		t.Errorf("--body=- is on the update with a body only: %q, %q", calls[0].Argv, calls[1].Argv)
	}
}

// Stage 6 adds one command, drafts update. There is no builder, no name and no path of
// the map for drafts delete or drafts list, and the check of the map fails if either is
// put into it.
func TestThereIsNoCommandToDeleteOrListDrafts(t *testing.T) {
	for name, p := range Paths() {
		if len(p) > 1 && p[1] == "drafts" && (len(p) != 3 || !slices.Contains([]string{"create", "send", "update"}, p[2])) {
			t.Errorf("%s: %q", name, p)
		}
		for _, w := range p {
			if w == "delete" || w == "list" && p[1] == "drafts" {
				t.Errorf("%s has the word %q: %q", name, w, p)
			}
		}
	}
	for _, p := range [][]string{{"mail", "drafts", "delete"}, {"mail", "drafts", "list"}, {"mail", "messages", "delete"}} {
		if got := mapProblems(map[Name][]string{"x": p}); len(got) == 0 {
			t.Errorf("%q passed the check of the map", p)
		}
	}
}
