package protonerr_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/protonerr"
)

// Synthetic answers, in the shape the pinned backend prints (ui/result.go).
const (
	movedJSON = `{"action":"moved","count":2,"dry_run":false,"ids":["id-1","id-2"],"kind":"message"}`
	sentJSON  = `{"action":"sent","count":1,"dry_run":false,"ids":["id-9"],"kind":"message","name":"Synthetic"}`
	errLine   = "Error: something the backend said\n"
)

// full is a full message id (88 characters) that starts with s.
func full(s string) string { return s + strings.Repeat("A", 86-len(s)) + "==" }

// mailbox is every command that changes messages, built for two ids, with the
// action each one prints.
func mailbox(t *testing.T) map[string]struct {
	argv   []string
	action string
} {
	t.Helper()
	b := protoncmd.Builder{Profile: "p"}
	must := func(argv []string, err error) []string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return argv
	}
	type c = struct {
		argv   []string
		action string
	}
	return map[string]c{
		"move":        {must(b.Move("Archive", full("id-1"), full("id-2"))), "moved"},
		"label":       {must(b.Label("L", full("id-1"), full("id-2"))), "labelled"},
		"unlabel":     {must(b.Unlabel("L", full("id-1"), full("id-2"))), "unlabelled"},
		"mark read":   {must(b.MarkRead(full("id-1"), full("id-2"))), "marked_read"},
		"mark unread": {must(b.MarkUnread(full("id-1"), full("id-2"))), "marked_unread"},
		"trash":       {must(b.Trash(full("id-1"), full("id-2"))), "trashed"},
	}
}

// start makes the fake answer argv with r and runs it with stdin.
func start(t *testing.T, f *fakebackend.Fake, argv []string, stdin string, r fakebackend.Run) (stdout, stderr []byte, exit int) {
	t.Helper()
	r.Argv = argv
	f.Answer(t, r)
	stdout, stderr, exit, err := f.StartWithStdin(context.Background(), strings.NewReader(stdin), argv...)
	if err != nil {
		t.Fatal(err)
	}
	return stdout, stderr, exit
}

// A non-zero exit of any of the five commands is an error and never a result,
// whatever stdout holds; so is every exit 0 whose output is not the result of
// that very command.
func TestEveryFailureOfAMailboxCommandIsAnErrorAndNeverASuccess(t *testing.T) {
	f := fakebackend.New(t)
	for name, c := range mailbox(t) {
		answer := strings.Replace(movedJSON, "moved", c.action, 1)
		for _, code := range []int{1, 2, 3, 4, 5, 6, 7, 8, 130, 9, 99, 255} {
			stdout, stderr, exit := start(t, f, c.argv, "", fakebackend.Run{Stdout: answer, Stderr: errLine, Exit: code})
			r, err := protonerr.ParseResult(exit, stdout, stderr, c.action)
			var e *protonerr.Error
			if !errors.As(err, &e) || e.Code != code || e.Line != "something the backend said" || r.Count != 0 || r.IDs != nil {
				t.Errorf("%s, exit %d: %+v, %v", name, code, r, err)
			}
		}
		for out, kind := range map[string]protonerr.Kind{
			"":                              protonerr.EmptyOutput,
			"\n":                            protonerr.EmptyOutput,
			"Moved 2 messages":              protonerr.BadOutput,
			`{"action":`:                    protonerr.BadOutput,
			`[]`:                            protonerr.BadOutput,
			`[` + answer + `]`:              protonerr.BadOutput,
			`42`:                            protonerr.BadOutput,
			`{}`:                            protonerr.BadOutput,
			`{"action":"` + c.action + `"}`: protonerr.BadOutput, // no count
			`{"action":"` + c.action + `","count":-1}`:               protonerr.BadOutput,
			`{"action":"` + c.action + `","count":"2"}`:              protonerr.BadOutput,
			`{"action":"someone else's","count":2,"dry_run":false}`:  protonerr.BadOutput,
			`{"action":"` + c.action + `","count":2,"dry_run":true}`: protonerr.BadOutput, // changed nothing
			`{"action":"` + c.action + `","count":2,"ids":"id-1"}`:   protonerr.BadOutput,
			`{"count":2,"dry_run":false}`:                            protonerr.BadOutput,
		} {
			stdout, stderr, exit := start(t, f, c.argv, "", fakebackend.Run{Stdout: out})
			r, err := protonerr.ParseResult(exit, stdout, stderr, c.action)
			var e *protonerr.Error
			if !errors.As(err, &e) || e.Kind != kind || r.Action != "" {
				t.Errorf("%s, exit 0, output %q: %+v, %v (want kind %s)", name, out, r, err, kind)
			}
		}
	}
}

// The success of a mailbox command is its result, and a result that reached fewer
// messages than were named is still a success, with the count and the ids that
// were reached (the backend names the refused ones only on stderr).
func TestTheResultOfAMailboxCommandCarriesWhatWasReached(t *testing.T) {
	f := fakebackend.New(t)
	for name, c := range mailbox(t) {
		for _, answer := range []struct {
			json  string
			count int
			ids   []string
		}{
			{`{"action":"` + c.action + `","count":2,"dry_run":false,"ids":["id-1","id-2"],"kind":"message"}`, 2, []string{"id-1", "id-2"}},
			{`{"action":"` + c.action + `","count":1,"dry_run":false,"ids":["id-2"],"kind":"message"}`, 1, []string{"id-2"}},
			{`{"action":"` + c.action + `","count":0,"dry_run":false,"kind":"message"}`, 0, nil},
		} {
			stdout, stderr, exit := start(t, f, c.argv, "", fakebackend.Run{Stdout: answer.json, Stderr: "Refused: id-1\n"})
			r, err := protonerr.ParseResult(exit, stdout, stderr, c.action)
			if err != nil || r.Action != c.action || r.Count != answer.count || !slices.Equal(r.IDs, answer.ids) {
				t.Errorf("%s: %+v, %v; want count %d, ids %q", name, r, err, answer.count, answer.ids)
			}
		}
	}
}

func sendAndReply(t *testing.T) map[string]protoncmd.Command {
	t.Helper()
	b := protoncmd.Builder{Profile: "p"}
	send, err := b.Send(protoncmd.SendSpec{To: []string{"a@example.test"}, Subject: "Synthetic", Body: "the body"})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := b.Reply(full("id-1"), protoncmd.ReplySpec{Body: "the body"})
	if err != nil {
		t.Fatal(err)
	}
	return map[string]protoncmd.Command{"send": send, "reply": reply}
}

// The exit codes a send or a reply can leave without the message being possibly
// out, and those that leave it possibly out.
func TestASendOrReplyThatMayHaveBeenSubmittedIsAnOutcomeUnknownError(t *testing.T) {
	f := fakebackend.New(t)
	definite := map[int]protonerr.Kind{1: protonerr.Other, 2: protonerr.Auth, 3: protonerr.NotFound, 4: protonerr.Other, 6: protonerr.Other, 8: protonerr.Other}
	for name, cmd := range sendAndReply(t) {
		for _, code := range []int{1, 2, 3, 4, 5, 6, 7, 8, 130, 9, 99, 255} {
			// Even with a result on stdout: a failing run is never a success.
			stdout, stderr, exit := start(t, f, cmd.Argv, cmd.Stdin, fakebackend.Run{Stdout: sentJSON, Stderr: errLine, Exit: code})
			r, err := protonerr.ParseSend(exit, stdout, stderr)
			var e *protonerr.Error
			if !errors.As(err, &e) || r.Action != "" || e.Code != code || e.Line != "something the backend said" {
				t.Fatalf("%s, exit %d: %+v, %v", name, code, r, err)
			}
			if kind, ok := definite[code]; ok {
				if e.Kind != kind || strings.Contains(err.Error(), "may have been sent") {
					t.Errorf("%s, exit %d: %q, want kind %s and no doubt about the send", name, code, err, kind)
				}
				continue
			}
			if e.Kind != protonerr.OutcomeUnknown || !strings.Contains(err.Error(), "may have been sent") || !strings.Contains(err.Error(), "check the Sent folder before trying again") ||
				!strings.Contains(err.Error(), "exited with code") || !strings.HasSuffix(err.Error(), "proton said: something the backend said") ||
				e.DraftID != "" || strings.Contains(err.Error(), "draft") {
				t.Errorf("%s, exit %d: %q (a one-shot send has no draft to name)", name, code, err)
			}
		}
	}
}

func TestExitZeroOfASendWithoutItsResultIsAnOutcomeUnknownError(t *testing.T) {
	f := fakebackend.New(t)
	for name, cmd := range sendAndReply(t) {
		for out, why := range map[string]string{
			"":                   "empty",
			"\n":                 "blank",
			"Sent the message":   "not JSON",
			`{"action":"sent",`:  "cut off",
			`[` + sentJSON + `]`: "an array",
			`{}`:                 "an empty object",
			`{"action":"moved","count":1,"dry_run":false,"ids":["id-9"]}`: "another action",
			`{"action":"sent","count":1,"dry_run":true,"ids":["id-9"]}`:   "a dry run",
			`{"action":"sent","count":0,"dry_run":false}`:                 "nothing sent",
			`{"action":"sent","count":2,"dry_run":false,"ids":["a","b"]}`: "two messages",
			`{"action":"sent","count":1,"dry_run":false}`:                 "no id",
			`{"action":"sent","count":1,"dry_run":false,"ids":[""]}`:      "an empty id",
			`{"action":"sent","count":1,"dry_run":false,"ids":["a","b"]}`: "two ids",
		} {
			stdout, stderr, exit := start(t, f, cmd.Argv, cmd.Stdin, fakebackend.Run{Stdout: out})
			r, err := protonerr.ParseSend(exit, stdout, stderr)
			var e *protonerr.Error
			if !errors.As(err, &e) || e.Kind != protonerr.OutcomeUnknown || e.Code != 0 || r.Action != "" ||
				!strings.Contains(err.Error(), "may have been sent") || !strings.Contains(err.Error(), "exited 0") {
				t.Errorf("%s, %s (%q): %+v, %v", name, why, out, r, err)
			}
		}
	}
}

// A run that was killed has no exit status of its own: Go reports -1. Here the
// fake waits on a standard input that never ends until its context is done.
func TestAKilledSendIsAnOutcomeUnknownError(t *testing.T) {
	for name, cmd := range sendAndReply(t) {
		f := fakebackend.New(t, fakebackend.Run{Argv: cmd.Argv, Stdout: sentJSON})
		pr, pw, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		stdout, stderr, exit, err := f.StartWithStdin(ctx, pr, cmd.Argv...)
		cancel()
		_ = pw.Close()
		_ = pr.Close()
		if err != nil || exit >= 0 {
			t.Fatalf("%s: the run was not killed: exit %d, %v", name, exit, err)
		}
		_, err = protonerr.ParseSend(exit, stdout, stderr)
		var e *protonerr.Error
		if !errors.As(err, &e) || e.Kind != protonerr.OutcomeUnknown || !strings.Contains(err.Error(), "stopped before it finished") ||
			!strings.Contains(err.Error(), "may have been sent") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestASuccessfulSendOrReplyIsItsResult(t *testing.T) {
	f := fakebackend.New(t)
	for name, cmd := range sendAndReply(t) {
		stdout, stderr, exit := start(t, f, cmd.Argv, cmd.Stdin, fakebackend.Run{Stdout: sentJSON + "\n", Stderr: "noise\n"})
		r, err := protonerr.ParseSend(exit, stdout, stderr)
		if err != nil || r.Action != "sent" || r.Count != 1 || !slices.Equal(r.IDs, []string{"id-9"}) || r.Name != "Synthetic" {
			t.Errorf("%s: %+v, %v", name, r, err)
		}
	}
}
