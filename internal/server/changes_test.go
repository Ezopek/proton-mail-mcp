package server_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/backendlock"
	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/fixtures"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
)

// fullIDs stand in for the recorded id-N placeholders, which the builders refuse:
// 22 URL-safe characters is a full id by the backend's rule.
func fullIDOf(n int) string { return fmt.Sprintf("syntheticMessageId%04d", n) }

var idA, idB, idC = fullIDOf(3), fullIDOf(4), fullIDOf(5)

// stage2Runs reads the set recorded for stage 2 and returns its runs with the
// placeholders of messages replaced by full synthetic ids (see mapIDs).
func stage2Runs(t *testing.T) []fakebackend.Run {
	t.Helper()
	runs := recordedRuns(t, "recorded-stage2", 3, 5)
	if len(runs) != 11 {
		t.Fatalf("the stage-2 set has %d runs, want 11", len(runs))
	}
	// The set was recorded when the server passed the label by name; it now passes
	// the id of the label. The answers are the recorded ones, the argument list is
	// the synthetic one, until the recorder's next run records it.
	for i := range runs {
		for j, a := range runs[i].Argv {
			if a == "--label=name-1" {
				runs[i].Argv[j] = "--label=id-2"
			}
		}
	}
	return runs
}

// recordedRuns reads a recorded set and returns its runs with every id-N
// placeholder from id-lo to id-hi replaced by a full synthetic id, in the argument
// lists and in the outputs alike. Equal placeholders stay equal.
func recordedRuns(t *testing.T, set string, lo, hi int) []fakebackend.Run {
	t.Helper()
	lock, err := backendlock.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join("..", "..", "testdata", "backend", lock.Tag, set, "fixtures")
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m fixtures.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	var runs []fakebackend.Run
	for _, e := range m.Entries {
		r := fakebackend.Run{Argv: plainTextReply(mapIDs(e.Argv, lo, hi)), Exit: e.Exit}
		for _, f := range []struct {
			file string
			dst  *string
		}{{e.Stdout, &r.Stdout}, {e.Stderr, &r.Stderr}} {
			if f.file == "" {
				continue
			}
			b, err := os.ReadFile(filepath.Join(dir, f.file))
			if err != nil {
				t.Fatal(err)
			}
			*f.dst = string(mapIDs([]string{string(b)}, lo, hi)[0])
		}
		runs = append(runs, r)
	}
	return runs
}

// plainTextReply adds the --html=false that the builder now puts on every reply to
// the key of a recorded "messages reply", which was recorded before it did. It is a
// stopgap, labelled as such: the answers are the recorded ones and only the request
// they are looked up by is brought up to date, until the run of the recorder for the
// send and reply path (fixturerecord --stage4) replaces these two sets, and the
// change of the tools to that path removes this function with them.
func plainTextReply(argv []string) []string {
	if !strings.HasPrefix(strings.Join(argv, " "), "mail messages reply ") || slices.Contains(argv, "--html=false") {
		return argv
	}
	i := slices.Index(argv, "--body=-")
	if i < 0 {
		return argv
	}
	return slices.Insert(slices.Clone(argv), i+1, "--html=false")
}

// mapIDs replaces id-lo to id-hi (the ids of the messages the recording changed or
// made) as a whole argument, or as a quoted JSON string. The others (the address,
// the label, the conversation, the attachments) are not message ids and stay.
func mapIDs(in []string, lo, hi int) []string {
	out := make([]string, len(in))
	for i, s := range in {
		for n := lo; n <= hi; n++ {
			s = strings.ReplaceAll(s, fmt.Sprintf("%q", fmt.Sprintf("id-%d", n)), fmt.Sprintf("%q", fullIDOf(n)))
			if s == fmt.Sprintf("id-%d", n) {
				s = fullIDOf(n)
			}
		}
		out[i] = s
	}
	return out
}

// ownLists are the account's own folders and labels as the tools read them, with
// ids that are not names: the lists are synthetic, the shape is the recorded one.
func ownLists(b protoncmd.Builder) []fakebackend.Run {
	return []fakebackend.Run{
		{Argv: b.Folders(), Stdout: `{"folders":[{"id":"folder-1","name":"Receipts","path":"Receipts"},{"id":"folder-2","name":"Updates","path":"Receipts/Updates"}],"count":2,"total":2}`},
		{Argv: b.Labels(), Stdout: `{"labels":[{"id":"id-2","name":"name-1","color":"#8080FF","type":1,"path":"name-1"}],"count":1,"total":1}`},
	}
}

func resultOf(t *testing.T, text string) (res struct {
	Action        string   `json:"action"`
	Requested     int      `json:"requested"`
	Changed       int      `json:"changed"`
	ChangedIDs    []string `json:"changed_ids"`
	NotChangedIDs []string `json:"not_changed_ids"`
	Complete      bool     `json:"complete"`
	Warning       string   `json:"warning"`
}) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), &res); err != nil {
		t.Fatalf("not a change result: %v\n%s", err, text)
	}
	return res
}

func sentID(t *testing.T, text string) string {
	t.Helper()
	m := decode(t, text)
	if m["action"] != "sent" {
		t.Fatalf("not a sent result: %s", text)
	}
	return m["id"].(string)
}

// The whole recorded sequence, through the tools: send, two replies, a move, a
// label attached and detached, a mark read and unread, and the trash. Every
// recorded run must be started by some call.
func TestTheChangingToolsAnswerFromTheRecordedStage2Set(t *testing.T) {
	runs := stage2Runs(t)
	// The stage-2 set holds no folders list; one synthetic run lets list_folders_labels
	// reach the recorded labels list.
	b := protoncmd.Builder{Profile: "test"}
	runs = append(runs, fakebackend.Run{Argv: b.Folders(), Stdout: `{"folders":[],"count":0,"total":0}`})
	f := fakebackend.New(t, runs...)
	cs := connect(t, f, t.TempDir())

	fl := decode(t, ok(t, cs, "list_folders_labels", nil))
	label := fl["labels"].(map[string]any)["labels"].([]any)[0].(map[string]any)["name"].(string)
	addr := decode(t, ok(t, cs, "list_addresses", nil))["addresses"].([]any)[0].(map[string]any)["email"].(string)
	attach := filepath.Join(t.TempDir(), "report.txt")

	sent := sentID(t, ok(t, cs, "send_message", map[string]any{
		"to": []string{addr}, "subject": "name-2", "body": "Synthetic body.\n--flag-looking line", "attachments": []string{attach},
	}))
	reply := sentID(t, ok(t, cs, "reply_to_message", map[string]any{"id": sent, "body": "Synthetic reply.", "attachments": []string{attach}}))
	replyAll := sentID(t, ok(t, cs, "reply_to_message", map[string]any{"id": sent, "body": "Synthetic reply.", "all": true, "attachments": []string{attach}}))
	if sent != idA || reply != idB || replyAll != idC {
		t.Errorf("ids of the new messages: %s %s %s, want %s %s %s", sent, reply, replyAll, idA, idB, idC)
	}

	check := func(tool string, args map[string]any, action string, ids ...string) {
		t.Helper()
		r := resultOf(t, ok(t, cs, tool, args))
		if r.Action != action || r.Requested != len(ids) || r.Changed != len(ids) || !slices.Equal(r.ChangedIDs, ids) ||
			len(r.NotChangedIDs) != 0 || !r.Complete || r.Warning != "" {
			t.Errorf("%s = %+v, want %s of %v, complete", tool, r, action, ids)
		}
	}
	check("move_messages", map[string]any{"ids": []string{sent}, "into": "archive"}, "moved", idA)
	check("add_label", map[string]any{"ids": []string{sent, reply}, "label": label}, "labelled", idA, idB)
	check("remove_label", map[string]any{"ids": []string{sent, reply}, "label": label}, "unlabelled", idA, idB)
	check("mark_messages", map[string]any{"ids": []string{sent}, "state": "read"}, "marked_read", idA)
	check("mark_messages", map[string]any{"ids": []string{sent}, "state": "unread"}, "marked_unread", idA)
	check("trash_messages", map[string]any{"ids": []string{sent, reply, replyAll}}, "trashed", idA, idB, idC)

	// What was started: every recorded run, and for the three sends the body on
	// stdin, never in the arguments, and the file to attach.
	used := map[string]bool{}
	for _, c := range f.Calls(t) {
		used[strings.Join(fixtures.Normalize(c.Argv), "\x00")] = true
		if !slices.Contains(c.Argv, "--body=-") {
			if c.Stdin != "" {
				t.Errorf("stdin %q for %v", c.Stdin, c.Argv)
			}
			continue
		}
		wantBody := "Synthetic reply."
		if c.Argv[2] == "send" {
			wantBody = "Synthetic body.\n--flag-looking line"
		}
		if c.Stdin != wantBody || !slices.Contains(c.Argv, "--attach="+attach) {
			t.Errorf("%v: stdin %q, want %q with the attachment", c.Argv, c.Stdin, wantBody)
		}
		for _, a := range c.Argv {
			if strings.Contains(a, "Synthetic") {
				t.Errorf("the body is in an argument: %v", c.Argv)
			}
		}
	}
	for _, r := range runs[:11] {
		if key := strings.Join(fixtures.Normalize(r.Argv), "\x00"); !used[key] {
			t.Errorf("no call started the recorded run %q", r.Argv)
		}
	}
}

func TestAChangeThatReachedFewerMessagesSaysSo(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	ids := []string{idA, idB, idC}
	trash, _ := b.Trash(ids...)
	trashOne, _ := b.Trash(idA)
	trashDup, _ := b.Trash(idA, idB, idA, idB)
	mark, _ := b.MarkRead(ids...)
	label, _ := b.Label("id-2", ids...)
	move, _ := b.Move("archive", ids...)
	f := fakebackend.New(t, append(ownLists(b),
		// two of three, as the backend prints a partial change
		fakebackend.Run{Argv: trash, Stdout: fmt.Sprintf(`{"action":"trashed","count":2,"dry_run":false,"kind":"message","ids":[%q,%q]}`, idA, idC), Stderr: "Error: not found\n"},
		// a count of two and no ids
		fakebackend.Run{Argv: mark, Stdout: `{"action":"marked_read","count":2,"dry_run":false,"kind":"message"}`},
		// nothing changed
		fakebackend.Run{Argv: label, Stdout: `{"action":"labelled","count":0,"dry_run":false,"kind":"message","ids":[]}`},
		// an id nobody asked for
		fakebackend.Run{Argv: move, Stdout: fmt.Sprintf(`{"action":"moved","count":3,"dry_run":false,"kind":"message","ids":[%q,%q,"other"]}`, idA, idB)},
		// the same ids twice are two messages
		fakebackend.Run{Argv: trashDup, Stdout: fmt.Sprintf(`{"action":"trashed","count":2,"dry_run":false,"kind":"message","ids":[%q,%q]}`, idA, idB)},
		fakebackend.Run{Argv: trashOne, Stdout: fmt.Sprintf(`{"action":"trashed","count":1,"dry_run":false,"kind":"message","ids":[%q]}`, idA)},
	)...)
	cs := connect(t, f, t.TempDir())

	r := resultOf(t, ok(t, cs, "trash_messages", map[string]any{"ids": ids}))
	if r.Complete || r.Changed != 2 || r.Requested != 3 || !slices.Equal(r.ChangedIDs, []string{idA, idC}) ||
		!slices.Equal(r.NotChangedIDs, []string{idB}) || !strings.Contains(r.Warning, "only 2 of 3") {
		t.Errorf("partial trash = %+v", r)
	}
	r = resultOf(t, ok(t, cs, "mark_messages", map[string]any{"ids": ids, "state": "read"}))
	if r.Complete || len(r.ChangedIDs) != 0 || r.Changed != 2 || !strings.Contains(r.Warning, "did not say which") {
		t.Errorf("no ids = %+v", r)
	}
	wantError(t, cs, "add_label", map[string]any{"ids": ids, "label": "name-1"}, "reported no change to any of the 3 messages", "nothing was changed")
	// Two of the three asked for and one nobody asked for is not a partial change
	// but an error that names the id.
	wantError(t, cs, "move_messages", map[string]any{"ids": ids, "into": "archive"}, "the backend reported a change to other messages: other")
	r = resultOf(t, ok(t, cs, "trash_messages", map[string]any{"ids": []string{idA, idB, idA, idB}}))
	if !r.Complete || r.Requested != 2 || r.Warning != "" {
		t.Errorf("duplicate ids = %+v", r)
	}
	r = resultOf(t, ok(t, cs, "trash_messages", map[string]any{"ids": []string{idA}}))
	if !r.Complete || r.Requested != 1 {
		t.Errorf("one of one = %+v", r)
	}
}

func TestEveryFailureOfAChangeIsAToolError(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	argvs := map[string][]string{}
	args := map[string]map[string]any{}
	add := func(tool string, argv []string, err error, a map[string]any) {
		if err != nil {
			t.Fatal(err)
		}
		argvs[tool], args[tool] = argv, a
	}
	a, err := b.Move("archive", idA)
	add("move_messages", a, err, map[string]any{"ids": []string{idA}, "into": "archive"})
	a, err = b.Label("id-2", idA)
	add("add_label", a, err, map[string]any{"ids": []string{idA}, "label": "name-1"})
	a, err = b.Unlabel("id-2", idA)
	add("remove_label", a, err, map[string]any{"ids": []string{idA}, "label": "name-1"})
	a, err = b.MarkUnread(idA)
	add("mark_messages", a, err, map[string]any{"ids": []string{idA}, "state": "unread"})
	a, err = b.Trash(idA)
	add("trash_messages", a, err, map[string]any{"ids": []string{idA}})
	send, err := b.Send(protoncmd.SendSpec{To: []string{"a@example.test"}, Subject: "s", Body: "b"})
	add("send_message", send.Argv, err, map[string]any{"to": []string{"a@example.test"}, "subject": "s", "body": "b"})
	reply, err := b.Reply(idA, protoncmd.ReplySpec{Body: "b"})
	add("reply_to_message", reply.Argv, err, map[string]any{"id": idA, "body": "b"})

	cases := map[int]string{
		1: "invalid use", 2: "not signed in", 3: "no such message", 4: "ambiguous", 6: "confirmation policy", 8: "unsupported",
	}
	for tool, argv := range argvs {
		for code, want := range cases {
			f := fakebackend.New(t, append(ownLists(b), fakebackend.Run{Argv: argv, Stderr: "Error: boom\n", Exit: code})...)
			cs := connect(t, f, t.TempDir())
			wantError(t, cs, tool, args[tool], want, "boom")
		}
		// An exit 5 is a network error for a change, and for a send it may be too late to tell.
		f := fakebackend.New(t, append(ownLists(b), fakebackend.Run{Argv: argv, Stderr: "Error: late\n", Exit: 5})...)
		want := "could not reach"
		if tool == "send_message" || tool == "reply_to_message" {
			want = "may have been sent"
		}
		wantError(t, connect(t, f, t.TempDir()), tool, args[tool], want, "late")

		// Exit 0 with something that is not the result of this command.
		for name, out := range map[string]string{
			"empty":       "",
			"text":        "done\n",
			"another":     `{"action":"other","count":1,"dry_run":false,"kind":"message","ids":["x"]}`,
			"a dry run":   `{"action":"x","count":1,"dry_run":true,"kind":"message","ids":["x"]}`,
			"no dry_run":  `{"action":"x","count":1,"ids":["x"]}`,
			"a list":      `[]`,
			"a bad count": `{"action":"x","count":-1,"dry_run":false,"ids":[]}`,
		} {
			f := fakebackend.New(t, append(ownLists(b), fakebackend.Run{Argv: argv, Stdout: out})...)
			text, isErr := call(t, connect(t, f, t.TempDir()), tool, args[tool])
			if !isErr {
				t.Errorf("%s with %s: not a tool error: %s", tool, name, text)
			}
		}
	}
}

func TestTheUnknownOutcomeOfASendReachesTheClient(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	send, _ := b.Send(protoncmd.SendSpec{To: []string{"a@example.test"}, Subject: "s", Body: "b"})
	reply, _ := b.Reply(idA, protoncmd.ReplySpec{Body: "b"})
	for _, c := range []struct {
		name string
		run  fakebackend.Run
	}{
		{"exit 5", fakebackend.Run{Stderr: "Error: timeout\n", Exit: 5}},
		{"exit 7", fakebackend.Run{Stderr: "Error: odd\n", Exit: 7}},
		{"interrupted", fakebackend.Run{Exit: 130}},
		{"unlisted code", fakebackend.Run{Exit: 99}},
		{"unreadable success", fakebackend.Run{Stdout: "sent\n"}},
		{"not one message", fakebackend.Run{Stdout: `{"action":"sent","count":2,"dry_run":false,"ids":["a","b"]}`}},
		{"no id", fakebackend.Run{Stdout: `{"action":"sent","count":1,"dry_run":false,"ids":[]}`}},
	} {
		for tool, argv := range map[string][]string{"send_message": send.Argv, "reply_to_message": reply.Argv} {
			c.run.Argv = argv
			f := fakebackend.New(t, c.run)
			args := map[string]any{"to": []string{"a@example.test"}, "subject": "s", "body": "b"}
			if tool == "reply_to_message" {
				args = map[string]any{"id": idA, "body": "b"}
			}
			wantError(t, connect(t, f, t.TempDir()), tool, args, "may have been sent", "check the Sent folder before trying again")
			if n := len(f.Calls(t)); n != 1 {
				t.Errorf("%s %s: %d runs, a failed send must not be retried", tool, c.name, n)
			}
		}
	}
	// A failure that happened before the request is a plain error.
	f := fakebackend.New(t, fakebackend.Run{Argv: send.Argv, Stderr: "Error: attachment missing\n", Exit: 1})
	text, _ := call(t, connect(t, f, t.TempDir()), "send_message", map[string]any{"to": []string{"a@example.test"}, "subject": "s", "body": "b"})
	if strings.Contains(text, "may have been sent") || !strings.Contains(text, "attachment missing") {
		t.Errorf("exit 1: %s", text)
	}
}

func TestSendAndReplyPassWhatTheyAreGiven(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	spec := protoncmd.SendSpec{From: "me@example.test", To: []string{"a@example.test", "b@example.test"}, CC: []string{"c@example.test"},
		BCC: []string{"d@example.test"}, Subject: "Hello", Body: "Line one\nLine two", Attach: []string{"/data/one.pdf", "/data/two.txt"}}
	send, _ := b.Send(spec)
	reply, _ := b.Reply(idA, protoncmd.ReplySpec{From: "me@example.test", Body: "Answer", Attach: []string{"/data/one.pdf"}, Everyone: true})
	f := fakebackend.New(t,
		fakebackend.Run{Argv: send.Argv, Stdout: `{"action":"sent","count":1,"dry_run":false,"kind":"message","ids":["new-1"],"name":"Hello"}`},
		fakebackend.Run{Argv: reply.Argv, Stdout: `{"action":"sent","count":1,"dry_run":false,"kind":"message","ids":["new-2"]}`},
	)
	cs := connect(t, f, t.TempDir())
	if id := sentID(t, ok(t, cs, "send_message", map[string]any{"from": spec.From, "to": spec.To, "cc": spec.CC, "bcc": spec.BCC,
		"subject": spec.Subject, "body": spec.Body, "attachments": spec.Attach})); id != "new-1" {
		t.Errorf("send id = %q", id)
	}
	if id := sentID(t, ok(t, cs, "reply_to_message", map[string]any{"id": idA, "from": "me@example.test", "body": "Answer", "all": true,
		"attachments": []string{"/data/one.pdf"}})); id != "new-2" {
		t.Errorf("reply id = %q", id)
	}
	calls := f.Calls(t)
	if len(calls) != 2 || calls[0].Stdin != spec.Body || calls[1].Stdin != "Answer" {
		t.Fatalf("calls = %+v", calls)
	}
	for _, want := range []string{"--from=me@example.test", "--to=a@example.test", "--to=b@example.test", "--cc=c@example.test", "--bcc=d@example.test", "--subject=Hello", "--attach=/data/one.pdf", "--attach=/data/two.txt"} {
		if !slices.Contains(calls[0].Argv, want) {
			t.Errorf("send argv lacks %s: %v", want, calls[0].Argv)
		}
	}
	for _, want := range []string{"--from=me@example.test", "--everyone=true", "--attach=/data/one.pdf"} {
		if !slices.Contains(calls[1].Argv, want) {
			t.Errorf("reply argv lacks %s: %v", want, calls[1].Argv)
		}
	}
}

// What the builders refuse never starts the backend.
func TestWhatTheBuildersRefuseNeverStartsTheBackend(t *testing.T) {
	f := fakebackend.New(t)
	cs := connect(t, f, t.TempDir())
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"trash_messages", map[string]any{"ids": []string{"a subject line"}}, "full message id"},
		{"trash_messages", map[string]any{"ids": []string{idA, "id-3"}}, "full message id"},
		{"trash_messages", map[string]any{"ids": []string{}}, "empty"},
		{"trash_messages", map[string]any{"ids": []string{""}}, "empty"},
		{"trash_messages", map[string]any{}, "ids"},
		{"move_messages", map[string]any{"ids": []string{idA}, "into": ""}, "empty"},
		{"move_messages", map[string]any{"ids": []string{idA}}, "into"},
		{"add_label", map[string]any{"ids": []string{idA}, "label": ""}, "empty"},
		{"remove_label", map[string]any{"ids": []string{"x"}, "label": "l"}, "full message id"},
		{"mark_messages", map[string]any{"ids": []string{idA}, "state": "starred"}, "read"},
		{"mark_messages", map[string]any{"ids": []string{idA}}, "state"},
		{"mark_messages", map[string]any{"ids": []string{"x"}, "state": "read"}, "full message id"},
		{"send_message", map[string]any{"subject": "s", "body": "b"}, "no recipient"},
		{"send_message", map[string]any{"to": []string{"a@example.test"}, "subject": "", "body": "b"}, "empty"},
		{"send_message", map[string]any{"to": []string{"a@example.test"}, "subject": "s", "body": ""}, "empty"},
		{"send_message", map[string]any{"to": []string{"a@example.test"}, "subject": "s", "body": "b", "attachments": []string{""}}, "empty"},
		{"reply_to_message", map[string]any{"id": "re: my subject", "body": "b"}, "full message id"},
		{"reply_to_message", map[string]any{"id": idA, "body": ""}, "empty"},
		// a filter is not a property of any of them
		{"trash_messages", map[string]any{"ids": []string{idA}, "from": "a@example.test"}, ""},
		{"trash_messages", map[string]any{"ids": []string{idA}, "all": true}, ""},
		{"move_messages", map[string]any{"ids": []string{idA}, "into": "archive", "unread": true}, ""},
		{"mark_messages", map[string]any{"ids": []string{idA}, "state": "read", "yes": true}, ""},
	} {
		wantError(t, cs, c.tool, c.args, c.want)
	}
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("the backend was started: %v", calls)
	}
}

// There is no tool that deletes (a draft included), empties or changes a setting, the
// only tools about drafts are the three that save and send them, and the five that
// change messages take ids and the one value they apply, nothing that could choose
// messages by a rule.
func TestNoToolDeletesOrChoosesMessagesByAFilter(t *testing.T) {
	cs := connect(t, fakebackend.New(t), t.TempDir())
	list, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	five := map[string][]string{
		"move_messages": {"ids", "into"}, "add_label": {"ids", "label"}, "remove_label": {"ids", "label"},
		"mark_messages": {"ids", "state"}, "trash_messages": {"ids"},
	}
	seen, drafts := 0, 0
	for _, tool := range list.Tools {
		for _, word := range []string{"delete", "remove_message", "purge", "empty", "setting", "settings", "folder_create", "create", "spam", "unsubscribe"} {
			if strings.Contains(tool.Name, word) {
				t.Errorf("tool %q is about %q", tool.Name, word)
			}
		}
		if strings.Contains(tool.Name, "draft") {
			if !slices.Contains([]string{"save_draft", "save_reply_draft", "send_draft"}, tool.Name) {
				t.Errorf("tool %q is about drafts and is not one of the three allowed", tool.Name)
			}
			drafts++
			continue
		}
		props, ok := five[tool.Name]
		if !ok {
			continue
		}
		seen++
		raw, _ := json.Marshal(tool.InputSchema)
		var s struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatal(err)
		}
		var got []string
		for name := range s.Properties {
			got = append(got, name)
		}
		slices.Sort(got)
		if !slices.Equal(got, props) {
			t.Errorf("%s takes %v, want only %v", tool.Name, got, props)
		}
	}
	if seen != len(five) {
		t.Errorf("%d of the five changing tools are there", seen)
	}
	if drafts != 3 {
		t.Errorf("%d tools about drafts, want exactly save_draft, save_reply_draft and send_draft", drafts)
	}
}

// A name is turned into the id of the account's own folder or label before the
// backend is asked to change anything, and it is the id that is passed.
func TestANameIsResolvedToTheIDOfAnOwnFolderOrLabel(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	done := func(action string, id string) string {
		return fmt.Sprintf(`{"action":%q,"count":1,"dry_run":false,"kind":"message","ids":[%q]}`, action, id)
	}
	move := func(into string) []string { a, _ := b.Move(into, idA); return a }
	label := func(l string) []string { a, _ := b.Label(l, idA); return a }
	unlabel := func(l string) []string { a, _ := b.Unlabel(l, idA); return a }
	f := fakebackend.New(t, append(ownLists(b),
		fakebackend.Run{Argv: move("folder-1"), Stdout: done("moved", idA)},
		fakebackend.Run{Argv: move("folder-2"), Stdout: done("moved", idA)},
		fakebackend.Run{Argv: move("archive"), Stdout: done("moved", idA)},
		fakebackend.Run{Argv: move("spam"), Stdout: done("moved", idA)},
		fakebackend.Run{Argv: label("id-2"), Stdout: done("labelled", idA)},
		fakebackend.Run{Argv: unlabel("id-2"), Stdout: done("unlabelled", idA)},
	)...)
	cs := connect(t, f, t.TempDir())
	for _, c := range []struct {
		tool string
		args map[string]any
		want []string
	}{
		{"move_messages", map[string]any{"ids": []string{idA}, "into": "Receipts"}, move("folder-1")},
		{"move_messages", map[string]any{"ids": []string{idA}, "into": "receipts"}, move("folder-1")},
		{"move_messages", map[string]any{"ids": []string{idA}, "into": "folder-1"}, move("folder-1")},
		// the path tells the two apart, and an own folder wins over a built-in name
		{"move_messages", map[string]any{"ids": []string{idA}, "into": "Receipts/Updates"}, move("folder-2")},
		{"move_messages", map[string]any{"ids": []string{idA}, "into": "Updates"}, move("folder-2")},
		{"move_messages", map[string]any{"ids": []string{idA}, "into": "Archive"}, move("archive")},
		{"move_messages", map[string]any{"ids": []string{idA}, "into": "SPAM"}, move("spam")},
		{"add_label", map[string]any{"ids": []string{idA}, "label": "name-1"}, label("id-2")},
		{"add_label", map[string]any{"ids": []string{idA}, "label": "NAME-1"}, label("id-2")},
		{"add_label", map[string]any{"ids": []string{idA}, "label": "id-2"}, label("id-2")},
		{"remove_label", map[string]any{"ids": []string{idA}, "label": "name-1"}, unlabel("id-2")},
	} {
		before := len(f.Calls(t))
		if r := resultOf(t, ok(t, cs, c.tool, c.args)); !r.Complete {
			t.Errorf("%s %v = %+v", c.tool, c.args, r)
		}
		calls := f.Calls(t)[before:]
		if last := calls[len(calls)-1].Argv; !slices.Equal(fixtures.Normalize(last), fixtures.Normalize(c.want)) {
			t.Errorf("%s %v started %v, want %v", c.tool, c.args, last, c.want)
		}
	}
}

// What is not the account's own, and is not inbox, archive, spam or trash, is
// refused with no change started; so is a name that nothing has, and a name that
// two have.
func TestABuiltInOrUnknownNameIsRefusedBeforeAnythingChanges(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	two := `{"labels":[{"id":"a1","name":"Work","path":"Work"},{"id":"a2","name":"work","path":"work"}],"count":2,"total":2}`
	f := fakebackend.New(t, ownLists(b)[0], fakebackend.Run{Argv: b.Labels(), Stdout: two})
	cs := connect(t, f, t.TempDir())
	for _, c := range []struct {
		tool string
		args map[string]any
		want []string
	}{
		{"move_messages", map[string]any{"ids": []string{idA}, "into": "Social"}, []string{"Social", "refused", "inbox, archive, spam and trash"}},
		{"move_messages", map[string]any{"ids": []string{idA}, "into": "Starred"}, []string{"Starred", "refused"}},
		{"move_messages", map[string]any{"ids": []string{idA}, "into": "no such folder"}, []string{"no such folder", "no folder"}},
		{"move_messages", map[string]any{"ids": []string{idA}, "into": " inbox"}, []string{"refused"}},
		{"move_messages", map[string]any{"ids": []string{idA}, "into": "0"}, []string{"refused"}},
		{"add_label", map[string]any{"ids": []string{idA}, "label": "Starred"}, []string{"Starred", "no label", "refused"}},
		{"remove_label", map[string]any{"ids": []string{idA}, "label": "Social"}, []string{"Social", "refused"}},
		{"add_label", map[string]any{"ids": []string{idA}, "label": "Work"}, []string{"more than one", "a1", "a2"}},
	} {
		wantError(t, cs, c.tool, c.args, c.want...)
	}
	for _, call := range f.Calls(t) {
		if slices.Contains(call.Argv, "move") || slices.Contains(call.Argv, "label") || slices.Contains(call.Argv, "unlabel") {
			t.Errorf("a change was started: %v", call.Argv)
		}
	}
}

// A list that is not the list the backend prints is an error, not an empty list.
func TestAnUnreadableListOfFoldersOrLabelsIsAnError(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	for _, out := range []string{`{"count":0}`, `{"folders":"x"}`, `[]`, `{"folders":null}`} {
		f := fakebackend.New(t, fakebackend.Run{Argv: b.Folders(), Stdout: out}, fakebackend.Run{Argv: b.Labels(), Stdout: `{"count":0}`})
		cs := connect(t, f, t.TempDir())
		wantError(t, cs, "move_messages", map[string]any{"ids": []string{idA}, "into": "archive"}, "list of folders")
		wantError(t, cs, "add_label", map[string]any{"ids": []string{idA}, "label": "x"}, "list of labels")
	}
}

// An id the backend reports changed and nobody asked for makes the result an
// error that names it, whether or not it also reached the messages asked for;
// "nothing was changed" is said only when the reported count is 0.
func TestAnIDNobodyAskedForIsAnError(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	trash, _ := b.Trash(idA, idB)
	trashOne, _ := b.Trash(idC)
	mark, _ := b.MarkRead(idA)
	label, _ := b.Unlabel("id-2", idA)
	f := fakebackend.New(t, append(ownLists(b),
		fakebackend.Run{Argv: trash, Stdout: fmt.Sprintf(`{"action":"trashed","count":3,"dry_run":false,"kind":"message","ids":[%q,%q,"x1"]}`, idA, idB)},
		// only unasked ids: this used to be reported as "nothing was changed"
		fakebackend.Run{Argv: trashOne, Stdout: `{"action":"trashed","count":2,"dry_run":false,"kind":"message","ids":["x1","x2"]}`},
		fakebackend.Run{Argv: mark, Stdout: `{"action":"marked_read","count":0,"dry_run":false,"kind":"message","ids":[]}`},
		fakebackend.Run{Argv: label, Stdout: `{"action":"unlabelled","count":1,"dry_run":false,"kind":"message"}`},
	)...)
	cs := connect(t, f, t.TempDir())
	wantError(t, cs, "trash_messages", map[string]any{"ids": []string{idA, idB}}, "the backend reported a change to other messages: x1", "2 asked for")
	text, _ := call(t, cs, "trash_messages", map[string]any{"ids": []string{idC}})
	if !strings.Contains(text, "the backend reported a change to other messages: x1, x2") || strings.Contains(text, "nothing was changed") {
		t.Errorf("only unasked ids: %s", text)
	}
	wantError(t, cs, "mark_messages", map[string]any{"ids": []string{idA}, "state": "read"}, "reported no change", "nothing was changed")
	// a count with no ids is a warning on a result, as before: nothing is named
	if r := resultOf(t, ok(t, cs, "remove_label", map[string]any{"ids": []string{idA}, "label": "name-1"})); r.Complete || !strings.Contains(r.Warning, "did not say which") {
		t.Errorf("a count and no ids = %+v", r)
	}
}

// The tools that take a message out of its folder or change a label or a flag
// say they are destructive; the one that only adds a label does not.
func TestTheDestructiveHintIsSetOnTheToolsThatChangeWhatWasThere(t *testing.T) {
	cs := connect(t, fakebackend.New(t), t.TempDir())
	list, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"trash_messages": true, "move_messages": true, "remove_label": true, "mark_messages": true, "add_label": false}
	seen := 0
	for _, tool := range list.Tools {
		d, in := want[tool.Name]
		if !in {
			continue
		}
		seen++
		if tool.Annotations == nil || tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint != d {
			t.Errorf("%s: destructiveHint = %v, want %v", tool.Name, tool.Annotations, d)
		}
	}
	if seen != len(want) {
		t.Errorf("%d of %d tools found", seen, len(want))
	}
}
