package server_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/fixtures"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
)

// stage3Runs reads the set recorded for stage 3, with the placeholders of the
// messages and drafts (id-2 to id-5) replaced by full synthetic ids. id-1 (the
// address), id-6 (the conversation) and the attachments stay.
func stage3Runs(t *testing.T) []fakebackend.Run {
	t.Helper()
	runs := recordedRuns(t, "recorded-stage3", 2, 5)
	if len(runs) != 9 {
		t.Fatalf("the stage-3 set has %d runs, want 9", len(runs))
	}
	return runs
}

func savedID(t *testing.T, text, action string) string {
	t.Helper()
	m := decode(t, text)
	if m["action"] != action || len(m) != 2 {
		t.Fatalf("not a %s result: %s", action, text)
	}
	return m["id"].(string)
}

// The whole recorded sequence, through the tools: a draft saved, a message sent,
// a reply and a reply-all saved as drafts to it, one of the drafts sent, and the
// three messages read back. Every recorded run must be started by some call.
func TestTheDraftToolsAnswerFromTheRecordedStage3Set(t *testing.T) {
	runs := stage3Runs(t)
	f := fakebackend.New(t, runs...)
	cs := connect(t, f, t.TempDir())
	addr := decode(t, ok(t, cs, "list_addresses", nil))["addresses"].([]any)[0].(map[string]any)["email"].(string)
	attach := filepath.Join(t.TempDir(), "report.txt")
	id := fullIDOf

	draft := savedID(t, ok(t, cs, "save_draft", map[string]any{
		"to": []string{addr}, "subject": "name-1", "body": "Synthetic body.\n--flag-looking line", "attachments": []string{attach},
	}), "created")
	sent := sentID(t, ok(t, cs, "send_message", map[string]any{"to": []string{addr}, "subject": "name-2", "body": "Synthetic body."}))
	reply := savedID(t, ok(t, cs, "save_reply_draft", map[string]any{"id": sent, "body": "Synthetic reply.", "attachments": []string{attach}}), "saved")
	replyAll := savedID(t, ok(t, cs, "save_reply_draft", map[string]any{"id": sent, "body": "Synthetic reply.", "all": true, "attachments": []string{attach}}), "saved")
	if draft != id(2) || sent != id(3) || reply != id(4) || replyAll != id(5) {
		t.Errorf("ids: draft %s, sent %s, reply draft %s, reply-all draft %s; want %s %s %s %s", draft, sent, reply, replyAll, id(2), id(3), id(4), id(5))
	}
	// The sent reply is the draft that was sent: the same id, and the kind of a message.
	if got := sentID(t, ok(t, cs, "send_draft", map[string]any{"id": reply})); got != reply {
		t.Errorf("send_draft returned %s, want the id of the draft %s", got, reply)
	}
	for _, m := range []string{sent, reply, replyAll} {
		decode(t, ok(t, cs, "get_message", map[string]any{"id": m}))
	}

	used := map[string]bool{}
	var saves int
	for _, c := range f.Calls(t) {
		used[strings.Join(fixtures.Normalize(c.Argv), "\x00")] = true
		if c.Argv[1] == "drafts" && c.Argv[2] == "send" || !slices.Contains(c.Argv, "--body=-") {
			if c.Stdin != "" {
				t.Errorf("stdin %q for %v", c.Stdin, c.Argv)
			}
			continue
		}
		wantBody := "Synthetic reply."
		switch c.Argv[1] {
		case "drafts":
			wantBody = "Synthetic body.\n--flag-looking line"
		case "messages":
			if c.Argv[2] == "send" {
				wantBody = "Synthetic body."
			}
		}
		if c.Stdin != wantBody {
			t.Errorf("%v: stdin %q, want %q", c.Argv, c.Stdin, wantBody)
		}
		for _, a := range c.Argv {
			if strings.Contains(a, "Synthetic") {
				t.Errorf("the body is in an argument: %v", c.Argv)
			}
		}
		if c.Argv[1] == "drafts" || slices.Contains(c.Argv, "--draft=true") {
			saves++
			if !slices.Contains(c.Argv, "--attach="+attach) {
				t.Errorf("%v lacks the attachment", c.Argv)
			}
		}
	}
	if saves != 3 {
		t.Errorf("%d saves started, want 3", saves)
	}
	for _, r := range runs {
		if key := strings.Join(fixtures.Normalize(r.Argv), "\x00"); !used[key] {
			t.Errorf("no call started the recorded run %q", r.Argv)
		}
	}
}

// The thread, as the recording shows it: the message that was answered, the reply-all
// draft saved to it and the reply that was sent from the other reply draft report the
// same conversation placeholder. (The recorded set keeps one read per argument list:
// the read of the first reply draft is replaced by the read of it after the send.)
func TestAReplyDraftAndTheSentReplyKeepTheConversationOfTheMessage(t *testing.T) {
	f := fakebackend.New(t, stage3Runs(t)...)
	cs := connect(t, f, t.TempDir())
	conversation := func(id string) string {
		t.Helper()
		c, ok := decode(t, ok(t, cs, "get_message", map[string]any{"id": id}))["conversation_id"].(string)
		if !ok || c == "" {
			t.Fatalf("no conversation_id for %s", id)
		}
		return c
	}
	orig := conversation(fullIDOf(3))
	if orig != "id-6" {
		t.Fatalf("the conversation of the message is %q, want the recorded id-6", orig)
	}
	reply := savedID(t, ok(t, cs, "save_reply_draft", map[string]any{"id": fullIDOf(3), "body": "Synthetic reply."}), "saved")
	replyAll := savedID(t, ok(t, cs, "save_reply_draft", map[string]any{"id": fullIDOf(3), "body": "Synthetic reply.", "all": true}), "saved")
	if c := conversation(replyAll); c != orig {
		t.Errorf("the reply-all draft is in conversation %s, the message in %s", c, orig)
	}
	sent := sentID(t, ok(t, cs, "send_draft", map[string]any{"id": reply}))
	if c := conversation(sent); c != orig {
		t.Errorf("the sent reply is in conversation %s, the message in %s", c, orig)
	}
}

func TestTheDraftToolsPassWhatTheyAreGiven(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	spec := protoncmd.SendSpec{From: "me@example.test", To: []string{"a@example.test", "b@example.test"}, CC: []string{"c@example.test"},
		BCC: []string{"d@example.test"}, Subject: "Hello", Body: "Line one\nLine two", Attach: []string{"/data/one.pdf", "/data/two.txt"}}
	create, _ := b.DraftCreate(spec)
	reply, _ := b.ReplyDraft(idA, protoncmd.ReplySpec{From: "me@example.test", Body: "Answer", Attach: []string{"/data/one.pdf"}, Everyone: true})
	send, _ := b.DraftSend(idB)
	f := fakebackend.New(t,
		fakebackend.Run{Argv: create.Argv, Stdout: `{"action":"created","count":1,"dry_run":false,"kind":"draft","ids":["new-1"],"name":"Hello"}`},
		fakebackend.Run{Argv: reply.Argv, Stdout: `{"action":"saved","count":1,"dry_run":false,"kind":"draft","ids":["new-2"]}`},
		fakebackend.Run{Argv: send, Stdout: fmt.Sprintf(`{"action":"sent","count":1,"dry_run":false,"kind":"message","ids":[%q]}`, idB)},
	)
	cs := connect(t, f, t.TempDir())
	if id := savedID(t, ok(t, cs, "save_draft", map[string]any{"from": spec.From, "to": spec.To, "cc": spec.CC, "bcc": spec.BCC,
		"subject": spec.Subject, "body": spec.Body, "attachments": spec.Attach}), "created"); id != "new-1" {
		t.Errorf("save_draft id = %q", id)
	}
	if id := savedID(t, ok(t, cs, "save_reply_draft", map[string]any{"id": idA, "from": "me@example.test", "body": "Answer", "all": true,
		"attachments": []string{"/data/one.pdf"}}), "saved"); id != "new-2" {
		t.Errorf("save_reply_draft id = %q", id)
	}
	if id := sentID(t, ok(t, cs, "send_draft", map[string]any{"id": idB})); id != idB {
		t.Errorf("send_draft id = %q", id)
	}
	calls := f.Calls(t)
	if len(calls) != 3 || calls[0].Stdin != spec.Body || calls[1].Stdin != "Answer" || calls[2].Stdin != "" {
		t.Fatalf("calls = %+v", calls)
	}
	for _, want := range []string{"--from=me@example.test", "--to=a@example.test", "--to=b@example.test", "--cc=c@example.test", "--bcc=d@example.test", "--subject=Hello", "--attach=/data/one.pdf", "--attach=/data/two.txt"} {
		if !slices.Contains(calls[0].Argv, want) {
			t.Errorf("save_draft argv lacks %s: %v", want, calls[0].Argv)
		}
	}
	for _, want := range []string{"--from=me@example.test", "--everyone=true", "--draft=true", "--attach=/data/one.pdf"} {
		if !slices.Contains(calls[1].Argv, want) {
			t.Errorf("save_reply_draft argv lacks %s: %v", want, calls[1].Argv)
		}
	}
}

func draftCommands(t *testing.T) (create, reply protoncmd.Command, send []string) {
	t.Helper()
	b := protoncmd.Builder{Profile: "test"}
	create, err := b.DraftCreate(protoncmd.SendSpec{To: []string{"a@example.test"}, Subject: "s", Body: "b"})
	if err != nil {
		t.Fatal(err)
	}
	reply, err = b.ReplyDraft(idA, protoncmd.ReplySpec{Body: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if send, err = b.DraftSend(idA); err != nil {
		t.Fatal(err)
	}
	return create, reply, send
}

var draftArgs = map[string]map[string]any{
	"save_draft":       {"to": []string{"a@example.test"}, "subject": "s", "body": "b"},
	"save_reply_draft": {"id": idA, "body": "b"},
	"send_draft":       {"id": idA},
}

// Every failure of a draft tool is a tool error, never a result. A failure of a
// save is a plain error for every exit code, because nothing was sent; the same
// codes of the send are "outcome unknown" when they may have come after the request.
func TestEveryFailureOfADraftToolIsAToolError(t *testing.T) {
	create, reply, send := draftCommands(t)
	argvs := map[string][]string{"save_draft": create.Argv, "save_reply_draft": reply.Argv, "send_draft": send}
	plain := map[int]string{1: "invalid use", 2: "not signed in", 3: "no such message", 4: "ambiguous", 6: "confirmation policy", 8: "unsupported"}
	for tool, argv := range argvs {
		for code, want := range plain {
			f := fakebackend.New(t, fakebackend.Run{Argv: argv, Stderr: "Error: boom\n", Exit: code})
			wantError(t, connect(t, f, t.TempDir()), tool, draftArgs[tool], want, "boom")
		}
		for code, want := range map[int]string{5: "could not reach", 7: "internal error", 130: "interrupted", 99: "unknown code"} {
			f := fakebackend.New(t, fakebackend.Run{Argv: argv, Stderr: "Error: late\n", Exit: code})
			if tool == "send_draft" {
				want = "may have been sent"
			}
			text, isErr := call(t, connect(t, f, t.TempDir()), tool, draftArgs[tool])
			if !isErr || !strings.Contains(text, want) {
				t.Errorf("%s exit %d: %q lacks %q (isError %v)", tool, code, text, want, isErr)
			}
			if tool != "send_draft" && strings.Contains(text, "may have been sent") {
				t.Errorf("%s exit %d: a save is never possibly sent: %s", tool, code, text)
			}
		}
		// Exit 0 with something that is not the result of this command. The tool's own
		// result is {action, kind}: created and draft, saved and draft, sent and message.
		own := map[string][2]string{"save_draft": {"created", "draft"}, "save_reply_draft": {"saved", "draft"}, "send_draft": {"sent", "message"}}[tool]
		action, kind := own[0], own[1]
		other := "message"
		if kind == "message" {
			other = "draft"
		}
		res := func(action, kind, count, dryRun, ids string) string {
			return fmt.Sprintf(`{"action":%q,"count":%s,"dry_run":%s,"kind":%q,"ids":%s}`, action, count, dryRun, kind, ids)
		}
		for name, out := range map[string]string{
			"empty":        "",
			"text":         "done\n",
			"a list":       `[]`,
			"a dry run":    res(action, kind, "1", "true", `["x"]`),
			"no dry_run":   fmt.Sprintf(`{"action":%q,"count":1,"kind":%q,"ids":["x"]}`, action, kind),
			"another":      res("other", kind, "1", "false", `["x"]`),
			"another kind": res(action, other, "1", "false", `["x"]`),
			"no kind":      fmt.Sprintf(`{"action":%q,"count":1,"dry_run":false,"ids":["x"]}`, action),
			"two ids":      res(action, kind, "2", "false", `["x","y"]`),
			"no id":        res(action, kind, "1", "false", `[]`),
			"an empty id":  res(action, kind, "1", "false", `[""]`),
			"a bad count":  res(action, kind, "-1", "false", `["x"]`),
		} {
			f := fakebackend.New(t, fakebackend.Run{Argv: argv, Stdout: out})
			text, isErr := call(t, connect(t, f, t.TempDir()), tool, draftArgs[tool])
			if !isErr {
				t.Errorf("%s with %s: not a tool error: %s", tool, name, text)
			}
		}
	}
}

// The result of a draft send that names another message than the draft is not the
// result of that command, and neither is a draft's kind.
func TestTheResultOfASendDraftNamesThatDraft(t *testing.T) {
	_, _, send := draftCommands(t)
	for name, out := range map[string]string{
		"another message": fmt.Sprintf(`{"action":"sent","count":1,"dry_run":false,"kind":"message","ids":[%q]}`, idB),
		"a draft kind":    fmt.Sprintf(`{"action":"sent","count":1,"dry_run":false,"kind":"draft","ids":[%q]}`, idA),
		"a saved result":  fmt.Sprintf(`{"action":"saved","count":1,"dry_run":false,"kind":"message","ids":[%q]}`, idA),
	} {
		f := fakebackend.New(t, fakebackend.Run{Argv: send, Stdout: out})
		wantError(t, connect(t, f, t.TempDir()), "send_draft", draftArgs["send_draft"], "may have been sent", "check the Sent folder before trying again")
		if n := len(f.Calls(t)); n != 1 {
			t.Errorf("%s: %d runs, a failed send must not be retried", name, n)
		}
	}
}

func TestTheUnknownOutcomeOfASendDraftReachesTheClient(t *testing.T) {
	_, _, send := draftCommands(t)
	for _, c := range []struct {
		name string
		run  fakebackend.Run
	}{
		{"exit 5", fakebackend.Run{Stderr: "Error: timeout\n", Exit: 5}},
		{"exit 7", fakebackend.Run{Stderr: "Error: odd\n", Exit: 7}},
		{"interrupted", fakebackend.Run{Exit: 130}},
		{"unlisted code", fakebackend.Run{Exit: 99}},
		{"unreadable success", fakebackend.Run{Stdout: "sent\n"}},
		{"not one message", fakebackend.Run{Stdout: `{"action":"sent","count":2,"dry_run":false,"kind":"message","ids":["a","b"]}`}},
		{"no id", fakebackend.Run{Stdout: `{"action":"sent","count":1,"dry_run":false,"kind":"message","ids":[]}`}},
	} {
		c.run.Argv = send
		f := fakebackend.New(t, c.run)
		wantError(t, connect(t, f, t.TempDir()), "send_draft", draftArgs["send_draft"], "may have been sent", "check the Sent folder before trying again")
		if n := len(f.Calls(t)); n != 1 {
			t.Errorf("%s: %d runs, a failed send must not be retried", c.name, n)
		}
	}
	// A failure that happened before the request is a plain error.
	f := fakebackend.New(t, fakebackend.Run{Argv: send, Stderr: "Error: no such draft\n", Exit: 3})
	text, _ := call(t, connect(t, f, t.TempDir()), "send_draft", draftArgs["send_draft"])
	if strings.Contains(text, "may have been sent") || !strings.Contains(text, "no such draft") {
		t.Errorf("exit 3: %s", text)
	}
}

// What the builders refuse never starts the backend, and the tools take no other
// option than the ones they list: no confirmation, schedule, password or filter.
func TestWhatTheBuildersRefuseNeverStartsTheBackendForDrafts(t *testing.T) {
	f := fakebackend.New(t)
	cs := connect(t, f, t.TempDir())
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"save_draft", map[string]any{"subject": "s", "body": "b"}, "no recipient"},
		{"save_draft", map[string]any{"to": []string{"a@example.test"}, "subject": "", "body": "b"}, "empty"},
		{"save_draft", map[string]any{"to": []string{"a@example.test"}, "subject": "s", "body": ""}, "empty"},
		{"save_draft", map[string]any{"to": []string{""}, "subject": "s", "body": "b"}, "empty"},
		{"save_draft", map[string]any{"to": []string{"a@example.test"}, "subject": "s", "body": "b", "attachments": []string{""}}, "empty"},
		{"save_reply_draft", map[string]any{"id": "re: my subject", "body": "b"}, "full message id"},
		{"save_reply_draft", map[string]any{"id": "id-3", "body": "b"}, "full message id"},
		{"save_reply_draft", map[string]any{"id": "", "body": "b"}, "empty"},
		{"save_reply_draft", map[string]any{"id": idA, "body": ""}, "empty"},
		{"save_reply_draft", map[string]any{"body": "b"}, "id"},
		{"send_draft", map[string]any{"id": "the draft about lunch"}, "full message id"},
		{"send_draft", map[string]any{"id": "id-4"}, "full message id"},
		{"send_draft", map[string]any{"id": ""}, "empty"},
		{"send_draft", map[string]any{}, "id"},
		{"send_draft", map[string]any{"id": idA, "yes": true}, ""},
		{"send_draft", map[string]any{"id": idA, "schedule": "tomorrow"}, ""},
		{"send_draft", map[string]any{"ids": []string{idA}}, ""},
		{"save_reply_draft", map[string]any{"id": idA, "body": "b", "draft": false}, ""},
	} {
		wantError(t, cs, c.tool, c.args, c.want)
	}
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("the backend was started: %v", calls)
	}
}
