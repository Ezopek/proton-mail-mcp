package protoncmd

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
)

const sentJSON = `{"action":"sent","count":1,"dry_run":false,"ids":["AAAAAAAAAAAAAAAAAAAAAA=="],"kind":"message","name":"Synthetic"}`

// body is text a flag parser or a process list could misread: it starts like a
// flag and holds a newline, a quote and a shell expansion.
const body = "--yes\nSECRET BODY TEXT \"quoted\" $(id) `id`\n"

// run starts the fake the way the server will start the backend: the argument
// list, and the body on standard input.
func run(t *testing.T, f *fakebackend.Fake, c Command) int {
	t.Helper()
	_, _, exit, err := f.StartWithStdin(context.Background(), strings.NewReader(c.Stdin), c.Argv...)
	if err != nil {
		t.Fatal(err)
	}
	return exit
}

// Every message body reaches the backend on its standard input and is absent from
// the argument list, however it looks.
func TestTheBodyOfASendAndOfAReplyIsOnStdinAndNeverInArgv(t *testing.T) {
	b := Builder{Profile: "p"}
	send, err := b.Send(SendSpec{To: []string{"a@example.test"}, Subject: "Hello", Body: body, Attach: []string{"/data/one.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := b.Reply(refID, ReplySpec{Body: body, Everyone: true})
	if err != nil {
		t.Fatal(err)
	}
	f := fakebackend.New(t,
		fakebackend.Run{Argv: send.Argv, Stdout: sentJSON},
		fakebackend.Run{Argv: reply.Argv, Stdout: sentJSON},
	)
	for _, c := range []Command{send, reply} {
		if exit := run(t, f, c); exit != 0 {
			t.Fatalf("%q: exit %d", c.Argv, exit)
		}
	}
	calls := f.Calls(t)
	if len(calls) != 2 {
		t.Fatalf("%d calls", len(calls))
	}
	for i, call := range calls {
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
}

// Values the backend could read as a flag stay values: each is one argument after
// its own flag (or, for the message of a reply, after the separator), so the whole
// argument list is the one that is expected and nothing else.
func TestValuesThatLookLikeFlagsNeverBecomeFlags(t *testing.T) {
	b := Builder{Profile: "p"}
	common := []string{"--output=json", "--quiet=true", "--no-input=true", "--no-log=true", "--profile=p"}
	for _, h := range []string{"-x", "--yes", "--all", "--profile=other", "--body=oops", "-", "--", "--help", "--attach=/etc/passwd"} {
		send, err := b.Send(SendSpec{From: h, To: []string{h}, CC: []string{h}, BCC: []string{h}, Subject: h, Body: "b", Attach: []string{h}})
		if err != nil {
			t.Fatalf("%q: %v", h, err)
		}
		wantSend := append(append([]string{"mail", "messages", "send"}, common...),
			"--from="+h, "--to="+h, "--cc="+h, "--bcc="+h, "--subject="+h, "--body=-", "--attach="+h)
		if !slices.Equal(send.Argv, wantSend) {
			t.Errorf("send %q:\n got %q\nwant %q", h, send.Argv, wantSend)
		}
		ref := id(strings.ReplaceAll(h, "/", "_")) // a full id holds no slash
		reply, err := b.Reply(ref, ReplySpec{From: h, Body: "b", Attach: []string{h}, Everyone: true})
		if err != nil {
			t.Fatalf("%q: %v", h, err)
		}
		wantReply := append(append([]string{"mail", "messages", "reply"}, common...),
			"--from="+h, "--body=-", "--html=false", "--attach="+h, "--everyone=true", "--", ref)
		if !slices.Equal(reply.Argv, wantReply) {
			t.Errorf("reply %q:\n got %q\nwant %q", h, reply.Argv, wantReply)
		}
	}
}

// What a send or a reply must never carry, for any values. The one exception is
// --html=false on a reply, exactly that and exactly once: a reply is plain text
// whatever the message it answers is (the backend otherwise matches the original).
func TestSendAndReplyNeverCarryAnOptionTheServerDoesNotOffer(t *testing.T) {
	b := Builder{}
	send, _ := b.Send(SendSpec{To: []string{"a@example.test"}, Subject: "s", Body: "b"})
	reply, _ := b.Reply(refID, ReplySpec{Body: "b"})
	forbidden := []string{"--yes", "-y", "--dry-run", "--draft", "--eml", "--send-at", "--expires", "--html", "--attach-inline", "--eo-password",
		"--eo-password-file", "--no-quote", "--request-receipt", "--force", "--all", "--confirm"}
	if n := countOf(send.Argv, "--html=false"); n != 0 {
		t.Errorf("send has --html=false %d times: %q", n, send.Argv)
	}
	if n := countOf(reply.Argv, "--html=false"); n != 1 {
		t.Errorf("reply has --html=false %d times, want once: %q", n, reply.Argv)
	}
	for name, argv := range map[string][]string{"send": send.Argv, "reply": withoutPlainText(reply.Argv)} {
		for _, f := range Flags(argv) {
			if slices.Contains(forbidden, f) {
				t.Errorf("%s: %s in %q", name, f, argv)
			}
		}
	}
}

// withoutPlainText removes the one --html=false of a reply, so that a check for
// --html finds only another value of it.
func withoutPlainText(argv []string) []string {
	i := slices.Index(argv, "--html=false")
	if i < 0 {
		return argv
	}
	return slices.Delete(slices.Clone(argv), i, i+1)
}
