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

// Synthetic answers of the draft commands, in the shape the pinned backend
// prints (ui/result.go): "drafts create" says created, "messages reply --draft"
// says saved, and "drafts send" says sent with the id of the draft it sent.
const (
	createdJSON    = `{"action":"created","count":1,"dry_run":false,"ids":["id-5"],"kind":"draft","name":"Synthetic"}`
	savedJSON      = `{"action":"saved","count":1,"dry_run":false,"ids":["id-5"],"kind":"draft","name":"Re: Synthetic"}`
	draftSentJSON  = `{"action":"sent","count":1,"dry_run":false,"ids":["id-7"],"kind":"message","name":"Synthetic"}`
	draftSentRaw   = "id-7"
	somethingSaid  = "something the backend said"
	unknownOutcome = "may have been sent"
)

// draftMakers is the two commands that make a draft: the argument list, the
// parser, and what the backend prints when it works.
func draftMakers(t *testing.T) map[string]struct {
	cmd   protoncmd.Command
	parse func(int, []byte, []byte) (protonerr.Result, error)
	ok    string
	other string // the result of the other one of the two, which is not this command's
} {
	t.Helper()
	b := protoncmd.Builder{Profile: "p"}
	create, err := b.DraftCreate(protoncmd.SendSpec{To: []string{"a@example.test"}, Subject: "Synthetic", Body: "the body"})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := b.ReplyDraft(full("id-1"), protoncmd.ReplySpec{Body: "the body"})
	if err != nil {
		t.Fatal(err)
	}
	type m = struct {
		cmd   protoncmd.Command
		parse func(int, []byte, []byte) (protonerr.Result, error)
		ok    string
		other string
	}
	return map[string]m{
		"drafts create": {create, protonerr.ParseDraftCreated, createdJSON, savedJSON},
		"reply --draft": {reply, protonerr.ParseDraftSaved, savedJSON, createdJSON},
	}
}

// Whatever the exit code, a run that makes a draft and fails is a plain error of
// its kind and never a result and never "outcome unknown": nothing was sent. That
// holds also for the codes after which a draft may be left behind (decisions.md,
// F12): the draft is not mail that went out.
func TestEveryFailureOfADraftCommandIsAPlainErrorAndNeverASuccess(t *testing.T) {
	f := fakebackend.New(t)
	kinds := map[int]protonerr.Kind{1: protonerr.Other, 2: protonerr.Auth, 3: protonerr.NotFound, 4: protonerr.Other, 5: protonerr.Network, 6: protonerr.Other,
		7: protonerr.Other, 8: protonerr.Other, 130: protonerr.Other, 9: protonerr.Unconfirmed, 99: protonerr.Other, 255: protonerr.Other, -1: protonerr.Other}
	for name, c := range draftMakers(t) {
		for code, kind := range kinds {
			// Even with a result on stdout: a failing run is never a success.
			stdout, stderr, exit := start(t, f, c.cmd.Argv, c.cmd.Stdin, fakebackend.Run{Stdout: c.ok, Stderr: errLine, Exit: max(code, 0)})
			if code < 0 {
				exit = code // a run that was killed has no status of its own
			}
			r, err := c.parse(exit, stdout, stderr)
			var e *protonerr.Error
			if !errors.As(err, &e) || e.Kind != kind || e.Code != exit || e.Line != somethingSaid || r.Action != "" || r.Count != 0 || r.IDs != nil ||
				strings.Contains(err.Error(), unknownOutcome) || !strings.HasSuffix(err.Error(), "proton said: "+somethingSaid) {
				t.Errorf("%s, exit %d: %+v, %v (want kind %s)", name, exit, r, err, kind)
			}
		}
	}
}

// Exit 0 with anything but the result of that very command, one new draft, is an
// error too: the empty output, text, a cut-off object, another action (among them
// "sent": the output of the reply that was not saved as a draft), a dry run, and
// a result that does not name exactly one id.
func TestExitZeroOfADraftCommandWithoutItsResultIsAnError(t *testing.T) {
	f := fakebackend.New(t)
	for name, c := range draftMakers(t) {
		action := strings.Split(strings.Split(c.ok, `"action":"`)[1], `"`)[0]
		for out, kind := range map[string]protonerr.Kind{
			"":                            protonerr.EmptyOutput,
			"\n":                          protonerr.EmptyOutput,
			"Saved the draft":             protonerr.BadOutput,
			`{"action":"` + action + `",`: protonerr.BadOutput,
			`[` + c.ok + `]`:              protonerr.BadOutput,
			`{}`:                          protonerr.BadOutput,
			c.other:                       protonerr.BadOutput,
			draftSentJSON:                 protonerr.BadOutput,
			strings.Replace(c.ok, `"dry_run":false`, `"dry_run":true`, 1):  protonerr.BadOutput,
			strings.Replace(c.ok, `"dry_run":false,`, ``, 1):               protonerr.BadOutput,
			strings.Replace(c.ok, `"kind":"draft"`, `"kind":"message"`, 1): protonerr.BadOutput,
			strings.Replace(c.ok, `,"kind":"draft"`, ``, 1):                protonerr.BadOutput,
			strings.Replace(c.ok, `"count":1`, `"count":0`, 1):             protonerr.BadOutput,
			strings.Replace(c.ok, `"count":1`, `"count":2`, 1):             protonerr.BadOutput,
			strings.Replace(c.ok, `"ids":["id-5"],`, ``, 1):                protonerr.BadOutput,
			strings.Replace(c.ok, `"id-5"`, `""`, 1):                       protonerr.BadOutput,
			strings.Replace(c.ok, `"id-5"`, `"id-5","id-6"`, 1):            protonerr.BadOutput,
			strings.Replace(c.ok, `"ids":["id-5"]`, `"ids":"id-5"`, 1):     protonerr.BadOutput,
		} {
			stdout, stderr, exit := start(t, f, c.cmd.Argv, c.cmd.Stdin, fakebackend.Run{Stdout: out})
			r, err := c.parse(exit, stdout, stderr)
			var e *protonerr.Error
			if !errors.As(err, &e) || e.Kind != kind || e.Code != 0 || r.Action != "" || r.IDs != nil {
				t.Errorf("%s, exit 0, output %q: %+v, %v (want kind %s)", name, out, r, err, kind)
			}
		}
	}
}

func TestASuccessfulDraftCommandIsItsResult(t *testing.T) {
	f := fakebackend.New(t)
	for name, c := range draftMakers(t) {
		stdout, stderr, exit := start(t, f, c.cmd.Argv, c.cmd.Stdin, fakebackend.Run{Stdout: c.ok + "\n", Stderr: "noise\n"})
		r, err := c.parse(exit, stdout, stderr)
		if err != nil || r.Count != 1 || !slices.Equal(r.IDs, []string{"id-5"}) || r.Action == "" {
			t.Errorf("%s: %+v, %v", name, r, err)
		}
	}
	// The names are those the backend printed.
	stdout, stderr, _ := start(t, f, draftMakers(t)["drafts create"].cmd.Argv, "", fakebackend.Run{Stdout: createdJSON})
	if r, err := protonerr.ParseDraftCreated(0, stdout, stderr); err != nil || r.Action != "created" || r.Name != "Synthetic" {
		t.Errorf("%+v, %v", r, err)
	}
	stdout, stderr, _ = start(t, f, draftMakers(t)["reply --draft"].cmd.Argv, "", fakebackend.Run{Stdout: savedJSON})
	if r, err := protonerr.ParseDraftSaved(0, stdout, stderr); err != nil || r.Action != "saved" || r.Name != "Re: Synthetic" {
		t.Errorf("%+v, %v", r, err)
	}
}

func draftSend(t *testing.T) protoncmd.Command {
	t.Helper()
	argv, err := protoncmd.Builder{Profile: "p"}.DraftSend(full("id-7"))
	if err != nil {
		t.Fatal(err)
	}
	return protoncmd.Command{Argv: argv}
}

// "drafts send" is judged as a send is: the exit codes that leave the message
// possibly out are the unknown outcome, the others are plain errors.
func TestADraftSendThatMayHaveBeenSubmittedIsAnOutcomeUnknownError(t *testing.T) {
	f := fakebackend.New(t)
	definite := map[int]protonerr.Kind{1: protonerr.Other, 2: protonerr.Auth, 3: protonerr.NotFound, 4: protonerr.Other, 6: protonerr.Other, 8: protonerr.Other}
	cmd := draftSend(t)
	for _, code := range []int{1, 2, 3, 4, 5, 6, 7, 8, 130, 9, 99, 255} {
		stdout, stderr, exit := start(t, f, cmd.Argv, "", fakebackend.Run{Stdout: draftSentJSON, Stderr: errLine, Exit: code})
		r, err := protonerr.ParseSendDraft(exit, stdout, stderr, draftSentRaw)
		var e *protonerr.Error
		if !errors.As(err, &e) || r.Action != "" || e.Code != code || e.Line != somethingSaid {
			t.Fatalf("exit %d: %+v, %v", code, r, err)
		}
		if kind, ok := definite[code]; ok {
			if e.Kind != kind || strings.Contains(err.Error(), unknownOutcome) || e.DraftID != "" || strings.Contains(err.Error(), draftSentRaw) {
				t.Errorf("exit %d: %q, want kind %s, no doubt about the send and no draft id", code, err, kind)
			}
			continue
		}
		if e.Kind != protonerr.OutcomeUnknown || !strings.Contains(err.Error(), unknownOutcome) || !strings.Contains(err.Error(), "check Sent and Drafts") ||
			!strings.Contains(err.Error(), "exited with code") || !strings.HasSuffix(err.Error(), "proton said: "+somethingSaid) {
			t.Errorf("exit %d: %q", code, err)
		}
		// The draft is kept by a failed "drafts send": its id is in the error, as a field
		// and in the text the model reads, with where to look for the message and what
		// to do: still in Drafts means not sent, and the retry is send_draft with the id.
		if e.DraftID != draftSentRaw || !strings.Contains(err.Error(), "the draft "+draftSentRaw+": if it is still in Drafts it was not sent, and the retry is send_draft with that id") {
			t.Errorf("exit %d: draft id %q, text %q", code, e.DraftID, err)
		}
	}
}

func TestExitZeroOfADraftSendWithoutItsResultIsAnOutcomeUnknownError(t *testing.T) {
	f := fakebackend.New(t)
	cmd := draftSend(t)
	for out, why := range map[string]string{
		"":                        "empty",
		"\n":                      "blank",
		"Sent the message":        "not JSON",
		`{"action":"sent",`:       "cut off",
		`[` + draftSentJSON + `]`: "an array",
		`{}`:                      "an empty object",
		createdJSON:               "another action",
		savedJSON:                 "the result of a draft that was saved",
		`{"action":"sent","count":1,"dry_run":true,"ids":["id-7"]}`:                 "a dry run",
		`{"action":"sent","count":1,"dry_run":false,"ids":["id-7"],"kind":"draft"}`: "a draft, not a message",
		`{"action":"sent","count":1,"dry_run":false,"ids":["id-7"]}`:                "no kind",
		`{"action":"sent","count":0,"dry_run":false}`:                               "nothing sent",
		`{"action":"sent","count":2,"dry_run":false,"ids":["a","b"]}`:               "two messages",
		`{"action":"sent","count":1,"dry_run":false}`:                               "no id",
		`{"action":"sent","count":1,"dry_run":false,"ids":[""]}`:                    "an empty id",
		// The result of another message than the draft that was asked for.
		`{"action":"sent","count":1,"dry_run":false,"ids":["id-8"]}`:  "another id",
		`{"action":"sent","count":1,"dry_run":false,"ids":["ID-7"]}`:  "an id that differs in case",
		`{"action":"sent","count":1,"dry_run":false,"ids":["id-7 "]}`: "an id that differs by a space",
	} {
		stdout, stderr, exit := start(t, f, cmd.Argv, "", fakebackend.Run{Stdout: out})
		r, err := protonerr.ParseSendDraft(exit, stdout, stderr, draftSentRaw)
		var e *protonerr.Error
		if !errors.As(err, &e) || e.Kind != protonerr.OutcomeUnknown || e.Code != 0 || r.Action != "" ||
			!strings.Contains(err.Error(), unknownOutcome) || !strings.Contains(err.Error(), "exited 0") || e.DraftID != draftSentRaw {
			t.Errorf("%s (%q): %+v, %v", why, out, r, err)
		}
	}
	// Asked for no id, it accepts no result: nothing can be checked against nothing.
	stdout, stderr, exit := start(t, f, cmd.Argv, "", fakebackend.Run{Stdout: draftSentJSON})
	if r, err := protonerr.ParseSendDraft(exit, stdout, stderr, ""); err == nil || r.Action != "" {
		t.Errorf("a result checked against no draft id: %+v, %v", r, err)
	}
}

func TestAKilledDraftSendIsAnOutcomeUnknownError(t *testing.T) {
	cmd := draftSend(t)
	f := fakebackend.New(t, fakebackend.Run{Argv: cmd.Argv, Stdout: draftSentJSON})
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
		t.Fatalf("the run was not killed: exit %d, %v", exit, err)
	}
	_, err = protonerr.ParseSendDraft(exit, stdout, stderr, draftSentRaw)
	var e *protonerr.Error
	if !errors.As(err, &e) || e.Kind != protonerr.OutcomeUnknown || !strings.Contains(err.Error(), "stopped before it finished") || !strings.Contains(err.Error(), unknownOutcome) || e.DraftID != draftSentRaw {
		t.Errorf("%v", err)
	}
}

func TestASuccessfulDraftSendIsItsResult(t *testing.T) {
	f := fakebackend.New(t)
	cmd := draftSend(t)
	stdout, stderr, exit := start(t, f, cmd.Argv, "", fakebackend.Run{Stdout: draftSentJSON + "\n", Stderr: "noise\n"})
	r, err := protonerr.ParseSendDraft(exit, stdout, stderr, draftSentRaw)
	if err != nil || r.Action != "sent" || r.Count != 1 || !slices.Equal(r.IDs, []string{draftSentRaw}) || r.Name != "Synthetic" {
		t.Errorf("%+v, %v", r, err)
	}
}

// "drafts update" prints "updated" for the draft it was given, under the id it was given.
// It sends nothing, so every failure is a plain error, and a result that is not about
// that very draft is an error too.
func TestADraftUpdateIsJudgedAsTheResultOfThatDraft(t *testing.T) {
	const updated = `{"action":"updated","count":1,"dry_run":false,"ids":["id-5"],"kind":"draft","name":"Synthetic"}`
	if r, err := protonerr.ParseDraftUpdated(0, []byte(updated+"\n"), []byte("noise\n"), "id-5"); err != nil || r.Action != "updated" || r.Name != "Synthetic" || !slices.Equal(r.IDs, []string{"id-5"}) {
		t.Errorf("%+v, %v", r, err)
	}
	for name, out := range map[string]string{
		"another draft": strings.Replace(updated, `"id-5"`, `"id-6"`, 1),
		"a saved draft": savedJSON,
		"a dry run":     strings.Replace(updated, `"dry_run":false`, `"dry_run":true`, 1),
		"a message":     strings.Replace(updated, `"kind":"draft"`, `"kind":"message"`, 1),
		"two ids":       strings.Replace(updated, `"id-5"`, `"id-5","id-6"`, 1),
		"no id":         strings.Replace(updated, `"ids":["id-5"],`, ``, 1),
		"text":          "Updated the draft",
	} {
		var e *protonerr.Error
		if r, err := protonerr.ParseDraftUpdated(0, []byte(out), nil, "id-5"); !errors.As(err, &e) || e.Kind != protonerr.BadOutput || r.Action != "" {
			t.Errorf("%s: %+v, %v", name, r, err)
		}
	}
	var e *protonerr.Error
	if _, err := protonerr.ParseDraftUpdated(0, nil, nil, "id-5"); !errors.As(err, &e) || e.Kind != protonerr.EmptyOutput {
		t.Errorf("empty output: %v", err)
	}
	for _, code := range []int{1, 2, 3, 4, 5, 6, 7, 8, 130, 99} {
		r, err := protonerr.ParseDraftUpdated(code, []byte(updated), []byte("Error: "+somethingSaid+"\n"), "id-5")
		if !errors.As(err, &e) || e.Kind == protonerr.OutcomeUnknown || e.Code != code || r.Action != "" || strings.Contains(err.Error(), unknownOutcome) {
			t.Errorf("exit %d: %+v, %v", code, r, err)
		}
	}
}
