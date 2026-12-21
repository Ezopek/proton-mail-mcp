package server_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/backendenv"
	"github.com/Ezopek/proton-mail-mcp/internal/backendlock"
	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/fixtures"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/server"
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
		r := fakebackend.Run{Argv: mapIDs(e.Argv, lo, hi), Exit: e.Exit}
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

// recordedRun is the run of a recorded set that answers argv.
func recordedRun(t *testing.T, set string, argv []string) fakebackend.Run {
	t.Helper()
	for _, r := range recordedRuns(t, set, 1, 0) {
		if slices.Equal(fixtures.Normalize(r.Argv), fixtures.Normalize(argv)) {
			return r
		}
	}
	t.Fatalf("the set %s has no run %v", set, argv)
	return fakebackend.Run{}
}

// ownLists are the account's own folders and labels as the tools read them: the
// lists that were recorded, the folders of stage 1 (the test account has none of
// its own) and the labels of stage 2 (one, id-2, named name-1).
func ownLists(t *testing.T, b protoncmd.Builder) []fakebackend.Run {
	t.Helper()
	return []fakebackend.Run{recordedRun(t, "recorded", b.Folders()), recordedRun(t, "recorded-stage2", b.Labels())}
}

// withFolders is ownLists with a synthetic list of folders in place of the empty
// one that was recorded: no recorded account has a folder of its own, and a name
// can only be told from a built-in one when there are some.
func withFolders(t *testing.T, b protoncmd.Builder) []fakebackend.Run {
	t.Helper()
	return []fakebackend.Run{
		{Argv: b.Folders(), Stdout: `{"folders":[{"id":"folder-1","name":"Receipts","path":"Receipts"},{"id":"folder-2","name":"Updates","path":"Receipts/Updates"}],"count":2,"total":2}`},
		ownLists(t, b)[1],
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

// The recorded sequence of the changes, through the tools: a move, a label attached
// and detached, a mark read and unread, and the trash, on the three messages the
// recording sent (id-3 to id-5). The three runs that sent them, "messages send" and
// two of "messages reply", are not started by any tool any more: send_message and
// reply_to_message go through a draft (send_test.go), and the recorder still makes
// those runs. Every other recorded run must be started by some call.
func TestTheChangingToolsAnswerFromTheRecordedStage2Set(t *testing.T) {
	runs := stage2Runs(t)
	// The stage-2 set holds no folders list; the recorded one of stage 1 lets
	// list_folders_labels reach the recorded labels list.
	b := protoncmd.Builder{Profile: "test"}
	runs = append(runs, ownLists(t, b)[0])
	f := fakebackend.New(t, runs...)
	cs := connect(t, f, t.TempDir())

	fl := decode(t, ok(t, cs, "list_folders_labels", nil))
	label := fl["labels"].(map[string]any)["labels"].([]any)[0].(map[string]any)["name"].(string)
	decode(t, ok(t, cs, "list_addresses", nil))

	check := func(tool string, args map[string]any, action string, ids ...string) {
		t.Helper()
		r := resultOf(t, ok(t, cs, tool, args))
		if r.Action != action || r.Requested != len(ids) || r.Changed != len(ids) || !slices.Equal(r.ChangedIDs, ids) ||
			len(r.NotChangedIDs) != 0 || !r.Complete || r.Warning != "" {
			t.Errorf("%s = %+v, want %s of %v, complete", tool, r, action, ids)
		}
	}
	sent, reply := idA, idB
	check("move_messages", map[string]any{"ids": []string{sent}, "into": "archive"}, "moved", idA)
	check("add_label", map[string]any{"ids": []string{sent, reply}, "label": label}, "labelled", idA, idB)
	check("remove_label", map[string]any{"ids": []string{sent, reply}, "label": label}, "unlabelled", idA, idB)
	check("mark_messages", map[string]any{"ids": []string{sent}, "state": "read"}, "marked_read", idA)
	check("mark_messages", map[string]any{"ids": []string{sent}, "state": "unread"}, "marked_unread", idA)
	check("trash_messages", map[string]any{"ids": []string{sent, reply, idC}}, "trashed", idA, idB, idC)

	used := map[string]bool{}
	for _, c := range f.Calls(t) {
		used[strings.Join(fixtures.Normalize(c.Argv), "\x00")] = true
		if c.Stdin != "" {
			t.Errorf("stdin %q for %v", c.Stdin, c.Argv)
		}
	}
	for _, r := range runs {
		sends := len(r.Argv) > 2 && r.Argv[1] == "messages" && (r.Argv[2] == "send" || r.Argv[2] == "reply")
		if key := strings.Join(fixtures.Normalize(r.Argv), "\x00"); !used[key] && !sends {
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
	f := fakebackend.New(t, append(ownLists(t, b),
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

	cases := map[int]string{
		1: "invalid use", 2: "not signed in", 3: "no such message", 4: "ambiguous", 6: "confirmation policy", 8: "unsupported",
	}
	for tool, argv := range argvs {
		for code, want := range cases {
			f := fakebackend.New(t, append(ownLists(t, b), fakebackend.Run{Argv: argv, Stderr: "Error: boom\n", Exit: code})...)
			cs := connect(t, f, t.TempDir())
			wantError(t, cs, tool, args[tool], want, "boom")
		}
		// An exit 5 is a network error.
		f := fakebackend.New(t, append(ownLists(t, b), fakebackend.Run{Argv: argv, Stderr: "Error: late\n", Exit: 5})...)
		wantError(t, connect(t, f, t.TempDir()), tool, args[tool], "could not reach", "late")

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
			f := fakebackend.New(t, append(ownLists(t, b), fakebackend.Run{Argv: argv, Stdout: out})...)
			text, isErr := call(t, connect(t, f, t.TempDir()), tool, args[tool])
			if !isErr {
				t.Errorf("%s with %s: not a tool error: %s", tool, name, text)
			}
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

// There is no tool that deletes (a draft or a filter included), empties or changes a setting (the filter tools are in filters.go), the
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
			if word == "create" && (tool.Name == "create_filter" || tool.Name == "create_sieve_filter") { // the two tools that make a filter, from a rule and from a script
				continue
			}
			if strings.Contains(tool.Name, word) {
				t.Errorf("tool %q is about %q", tool.Name, word)
			}
		}
		if strings.Contains(tool.Name, "draft") {
			if !slices.Contains([]string{"save_draft", "save_reply_draft", "update_draft", "send_draft"}, tool.Name) {
				t.Errorf("tool %q is about drafts and is not one of the four allowed", tool.Name)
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
	if drafts != 4 {
		t.Errorf("%d tools about drafts, want exactly save_draft, save_reply_draft, update_draft and send_draft", drafts)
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
	f := fakebackend.New(t, append(withFolders(t, b),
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
	f := fakebackend.New(t, ownLists(t, b)[0], fakebackend.Run{Argv: b.Labels(), Stdout: two})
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
	f := fakebackend.New(t, append(ownLists(t, b),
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

// A change that may have reached Proton without an answer (exit 9) is reported as
// one whose outcome must be checked before it is tried again, never as a plain
// failure, and the server never starts it a second time.
func TestAnUnconfirmedChangeTellsTheClientToCheckBeforeRetrying(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	mark, err := b.MarkRead(idA)
	if err != nil {
		t.Fatal(err)
	}
	move, err := b.Trash(idA)
	if err != nil {
		t.Fatal(err)
	}
	f := fakebackend.New(t,
		fakebackend.Run{Argv: mark, Stderr: "Error: no answer\n", Exit: 9},
		fakebackend.Run{Argv: move, Stderr: "Error: no answer\n", Exit: 9},
	)
	cs := connect(t, f, t.TempDir())
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"mark_messages", map[string]any{"ids": []string{idA}, "state": "read"}},
		{"trash_messages", map[string]any{"ids": []string{idA}}},
	} {
		before := len(f.Calls(t))
		text, isErr := call(t, cs, c.tool, c.args)
		if !isErr {
			t.Fatalf("%s: not an error: %s", c.tool, text)
		}
		for _, want := range []string{"did not confirm", "may or may not have been made", "check", "before trying again", "do not repeat it blindly"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: %q lacks %q", c.tool, text, want)
			}
		}
		if strings.Contains(text, "unknown code") || strings.Contains(text, "exit code 9") {
			t.Errorf("%s: reported as a plain failure: %q", c.tool, text)
		}
		if n := len(f.Calls(t)) - before; n != 1 {
			t.Errorf("%s: %d runs, an unconfirmed change must not be repeated", c.tool, n)
		}
	}
}

// The server never lets the backend ask a question: every run carries --no-input,
// has no terminal on its standard input, and sees none of the variables and files
// of a confirmation policy (PROTON_CONFIRM, and the configuration file in the
// private home). Without a terminal the backend, under a policy that asks, fails at
// once instead of waiting for an answer (it needs --yes, which the server never passes).
func TestTheBackendNeverHasToAnswerAConfirmationPrompt(t *testing.T) {
	t.Setenv("PROTON_CONFIRM", "all")
	home := t.TempDir()
	list := argvOf(t, func(b protoncmd.Builder) ([]string, error) { return b.List(protoncmd.ListFilter{}) })
	f := fakebackend.New(t, fakebackend.Run{Argv: list, Stdout: "[]"})
	env := backendenv.Env(runtime.GOOS, os.Environ(), home)
	for _, kv := range env {
		if strings.HasPrefix(kv, "PROTON_") {
			t.Fatalf("the backend would see %s", kv)
		}
	}
	cs := connectWith(t, server.Config{Exe: f.Exe, Profile: "test", DownloadDir: t.TempDir(), Env: env})
	if text, isErr := call(t, cs, "list_messages", nil); isErr {
		t.Fatalf("the call failed: %s", text)
	}
	calls := f.Calls(t)
	if len(calls) == 0 {
		t.Fatal("the backend did not run")
	}
	for _, c := range calls {
		if !slices.Contains(c.Argv, "--no-input=true") || slices.Contains(c.Argv, "--yes") || slices.Contains(c.Argv, "--yes=true") {
			t.Errorf("argument list %v", c.Argv)
		}
	}
}
