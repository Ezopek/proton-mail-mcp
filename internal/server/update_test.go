package server_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
)

// stage6Runs reads the set recorded for stage 6, with the placeholders id-2 to id-16
// (the message that was answered and the drafts) replaced by full synthetic ids. id-1,
// the address, stays. The recording names its drafts as follows:
//
//	id-4  the reply draft saved without a sender          id-5   the second reply draft: --from=id-1, no signature,
//	                                                               updated by body, then by subject
//	id-7  a draft with no signature                        id-9   a draft with the signature
//	id-11 a draft whose recipients were replaced           id-13  a draft that an attachment was added to
//	id-16 a draft whose attachment was removed
//
// A fixture is keyed by its argument list, so the one read of id-5 is the later one,
// after the subject was changed: it is a read of the draft out of its thread.
func stage6Runs(t *testing.T) []fakebackend.Run {
	t.Helper()
	runs := recordedRuns(t, "recorded-stage6", 2, 16)
	if len(runs) != 21 {
		t.Fatalf("the stage-6 set has %d entries, want 21", len(runs))
	}
	return runs
}

type updated struct {
	Action  string   `json:"action"`
	ID      string   `json:"id"`
	From    string   `json:"from"`
	To      []string `json:"to"`
	CC      []string `json:"cc"`
	BCC     []string `json:"bcc"`
	Subject string   `json:"subject"`
}

// updatedOf decodes the result of update_draft; it has exactly these seven fields, and
// the three lists are always arrays.
func updatedOf(t *testing.T, text string) updated {
	t.Helper()
	var u updated
	if err := json.Unmarshal([]byte(text), &u); err != nil {
		t.Fatalf("not an update result: %v\n%s", err, text)
	}
	if m := decode(t, text); len(m) != 7 || m["to"] == nil || m["cc"] == nil || m["bcc"] == nil {
		t.Fatalf("the result has %d fields, want 7 with all three lists: %s", len(m), text)
	}
	return u
}

// The body of a reply draft is changed and nothing else is passed: the command has
// the body (plain text) and the id, and no subject, no recipient and no parent, so
// nothing in it can move the draft out of its thread or to other people. The answer
// is what the draft shows when it is read back, as save_reply_draft shows it: the
// recipients are the ones of the first reply draft the recording made.
func TestUpdateDraftChangesTheBodyOfAReplyDraftAndKeepsItsRecipients(t *testing.T) {
	f := fakebackend.New(t, stage6Runs(t)...)
	cs := connect(t, f, t.TempDir())
	id := fullIDOf
	const body = "Synthetic new body.\n--flag-looking line"

	got := updatedOf(t, ok(t, cs, "update_draft", map[string]any{"id": id(5), "body": body}))
	first := decode(t, ok(t, cs, "get_message", map[string]any{"id": id(4)}))
	read := decode(t, ok(t, cs, "get_message", map[string]any{"id": id(5)}))

	if got.Action != "updated" || got.ID != id(5) || got.From != "user-1@example.test" || !slices.Equal(got.To, []string{"user-1@example.test"}) ||
		len(got.CC) != 0 || len(got.BCC) != 0 || got.Subject != read["subject"] {
		t.Errorf("update_draft = %+v, the draft reads as %v", got, read)
	}
	if to := first["to"].([]any)[0].(map[string]any)["Address"]; to != got.To[0] {
		t.Errorf("the reply draft was to %v, after the update it is to %v", to, got.To)
	}
	calls := f.Calls(t)
	var update []string
	for _, c := range calls {
		if c.Argv[1] == "drafts" {
			update = c.Argv
			if c.Stdin != body {
				t.Errorf("stdin %q, want the body", c.Stdin)
			}
		}
	}
	if update == nil {
		t.Fatalf("no drafts update ran: %v", calls)
	}
	for _, a := range update {
		if strings.HasPrefix(a, "--subject") || strings.HasPrefix(a, "--to") || strings.HasPrefix(a, "--cc") || strings.HasPrefix(a, "--bcc") ||
			strings.HasPrefix(a, "--from") || strings.HasPrefix(a, "--no-signature") || strings.Contains(a, "Synthetic") {
			t.Errorf("a body-only update passes %q: %v", a, update)
		}
	}
	if !slices.Contains(update, "--body=-") || !slices.Contains(update, "--html=false") || update[len(update)-2] != "--" || update[len(update)-1] != id(5) {
		t.Errorf("argv = %v", update)
	}
	// Nothing is sent, and the update is the one write: the update, its read back and
	// the two reads of this test.
	if v := verbs(calls); !slices.Equal(v, []string{"drafts update", "messages get", "messages get", "messages get"}) {
		t.Errorf("runs = %v", v)
	}
}

// A change of the subject alone passes the subject and no body, and the answer shows
// the subject the draft has now.
func TestUpdateDraftChangesTheSubjectAlone(t *testing.T) {
	f := fakebackend.New(t, stage6Runs(t)...)
	cs := connect(t, f, t.TempDir())
	got := updatedOf(t, ok(t, cs, "update_draft", map[string]any{"id": fullIDOf(5), "subject": "name-7"}))
	if got.Action != "updated" || got.ID != fullIDOf(5) || got.Subject != "name-7" {
		t.Errorf("update_draft = %+v", got)
	}
	argv := f.Calls(t)[0].Argv
	if !slices.Contains(argv, "--subject=name-7") || slices.Contains(argv, "--body=-") || slices.Contains(argv, "--html=false") {
		t.Errorf("argv = %v", argv)
	}
}

// A recipient list that is given replaces the draft's list: the draft that the recording
// updated with one address is, read back, to that address and no other.
func TestUpdateDraftReplacesARecipientList(t *testing.T) {
	f := fakebackend.New(t, stage6Runs(t)...)
	cs := connect(t, f, t.TempDir())
	got := updatedOf(t, ok(t, cs, "update_draft", map[string]any{"id": fullIDOf(11), "to": []string{"user-3@example.test"}}))
	if got.ID != fullIDOf(11) || !slices.Equal(got.To, []string{"user-3@example.test"}) || len(got.CC) != 0 || len(got.BCC) != 0 || got.Subject != "name-10" {
		t.Errorf("update_draft = %+v", got)
	}
	argv := f.Calls(t)[0].Argv
	if !slices.Contains(argv, "--to=user-3@example.test") || slices.Contains(argv, "--body=-") || slices.Contains(argv, "--subject=name-10") {
		t.Errorf("argv = %v", argv)
	}
}

// An attachment is added by its path, and another is removed by its name; what the
// draft holds afterwards is what get_message reads.
func TestUpdateDraftAddsAnAttachmentAndRemovesAnother(t *testing.T) {
	f := fakebackend.New(t, stage6Runs(t)...)
	cs := connect(t, f, t.TempDir())
	attach := filepath.Join(t.TempDir(), "report.txt")
	names := func(id string) []string {
		var out []string
		for _, a := range decode(t, ok(t, cs, "get_message", map[string]any{"id": id}))["attachments"].([]any) {
			out = append(out, a.(map[string]any)["name"].(string))
		}
		return out
	}

	updatedOf(t, ok(t, cs, "update_draft", map[string]any{"id": fullIDOf(13), "attachments": []string{attach}}))
	if got := names(fullIDOf(13)); !slices.Equal(got, []string{"name-12"}) {
		t.Errorf("the draft with the attachment added holds %v", got)
	}
	updatedOf(t, ok(t, cs, "update_draft", map[string]any{"id": fullIDOf(16), "remove_attachments": []string{"name-12"}}))
	if got := names(fullIDOf(16)); len(got) != 0 {
		t.Errorf("the draft with the attachment removed holds %v", got)
	}
	var adds, removes []string
	for _, c := range f.Calls(t) {
		if c.Argv[1] != "drafts" {
			continue
		}
		for _, a := range c.Argv {
			if strings.HasPrefix(a, "--attach=") {
				adds = append(adds, a)
			}
			if strings.HasPrefix(a, "--detach=") {
				removes = append(removes, a)
			}
		}
	}
	if !slices.Equal(adds, []string{"--attach=" + attach}) || !slices.Equal(removes, []string{"--detach=name-12"}) {
		t.Errorf("--attach %v, --detach %v", adds, removes)
	}
}

// The option that leaves the signature out is passed when it is asked for, and only then.
// The two recorded drafts differ in nothing else; the recording's own checks are the
// evidence of what each holds (a recorded body is a placeholder).
func TestSaveDraftLeavesOutTheSignatureWhenAskedTo(t *testing.T) {
	f := fakebackend.New(t, stage6Runs(t)...)
	cs := connect(t, f, t.TempDir())
	for _, c := range []struct {
		subject string
		without bool
		id      string
	}{{"name-8", true, fullIDOf(7)}, {"name-9", false, fullIDOf(9)}} {
		args := map[string]any{"to": []string{"user-1@example.test"}, "subject": c.subject, "body": "Synthetic body."}
		if c.without {
			args["no_signature"] = true
		}
		if got := savedID(t, ok(t, cs, "save_draft", args), "created"); got != c.id {
			t.Errorf("%s: id %s, want %s", c.subject, got, c.id)
		}
	}
	calls := f.Calls(t)
	if len(calls) != 2 || !slices.Contains(calls[0].Argv, "--no-signature=true") || slices.ContainsFunc(calls[1].Argv, func(a string) bool { return strings.HasPrefix(a, "--no-signature") }) {
		t.Errorf("calls = %+v", calls)
	}
}

// The same option on a reply draft: the recorded reply draft that was saved with it.
func TestSaveReplyDraftLeavesOutTheSignatureWhenAskedTo(t *testing.T) {
	f := fakebackend.New(t, stage6Runs(t)...)
	cs := connect(t, f, t.TempDir())
	got := answerOf(t, ok(t, cs, "save_reply_draft", map[string]any{"id": fullIDOf(2), "from": "id-1", "body": "Synthetic body.", "no_signature": true}))
	if got.Action != "saved" || got.ID != fullIDOf(5) || got.From != "user-1@example.test" || !slices.Equal(got.To, []string{"user-1@example.test"}) {
		t.Errorf("save_reply_draft = %+v", got)
	}
	argv := f.Calls(t)[0].Argv
	if !slices.Contains(argv, "--no-signature=true") || !slices.Contains(argv, "--draft=true") || !slices.Contains(argv, "--from=id-1") {
		t.Errorf("argv = %v", argv)
	}
}

// The tools that send, and the one that changes a draft, do not take the option: a
// signature is left out of a draft that is saved, and an update adds none.
func TestOnlyTheTwoSaveToolsTakeNoSignature(t *testing.T) {
	f := fakebackend.New(t)
	cs := connect(t, f, t.TempDir())
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"send_message", map[string]any{"to": []string{"a@example.test"}, "subject": "s", "body": "b", "no_signature": true}},
		{"reply_to_message", map[string]any{"id": idA, "body": "b", "no_signature": true}},
		{"update_draft", map[string]any{"id": idA, "body": "b", "no_signature": true}},
		{"send_draft", map[string]any{"id": idA, "no_signature": true}},
	} {
		wantError(t, cs, c.tool, c.args)
	}
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("the backend was started: %v", calls)
	}
}

// What the builder refuses is refused before anything runs, and the tool takes no
// other field than the ones it lists.
func TestUpdateDraftRefusesWhatTheBuilderRefusesBeforeAnythingRuns(t *testing.T) {
	f := fakebackend.New(t)
	cs := connect(t, f, t.TempDir())
	for _, c := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"nothing to change", map[string]any{"id": idA}, "nothing"},
		{"an empty list alone", map[string]any{"id": idA, "to": []string{}}, "empty list"},
		{"an empty body with a recipient", map[string]any{"id": idA, "body": "", "to": []string{"a@example.test"}}, "body is empty"},
		{"an empty subject with a body", map[string]any{"id": idA, "subject": "", "body": "b"}, "subject is empty"},
		{"an empty sender with a body", map[string]any{"id": idA, "from": "", "body": "b"}, "from is empty"},
		{"an empty bcc with a body", map[string]any{"id": idA, "body": "b", "bcc": []string{}}, "bcc is an empty list"},
		{"an empty cc with a subject", map[string]any{"id": idA, "subject": "s", "cc": []string{}}, "cc is an empty list"},
		{"empty attachment lists change nothing", map[string]any{"id": idA, "attachments": []string{}, "remove_attachments": []string{}}, "nothing"},
		{"a short id", map[string]any{"id": "id-5", "body": "b"}, "full message id"},
		{"words, not an id", map[string]any{"id": "the draft about lunch", "body": "b"}, "full message id"},
		{"no id", map[string]any{"body": "b"}, "id"},
		{"an empty id", map[string]any{"id": "", "body": "b"}, "empty"},
		{"an empty recipient", map[string]any{"id": idA, "to": []string{""}}, "empty"},
		{"an empty path", map[string]any{"id": idA, "attachments": []string{""}}, "empty"},
		{"an empty name to remove", map[string]any{"id": idA, "remove_attachments": []string{""}}, "empty"},
		{"a field that does not exist", map[string]any{"id": idA, "body": "b", "draft": false}, ""},
		{"a send", map[string]any{"id": idA, "body": "b", "send": true}, ""},
		{"a clear of a list", map[string]any{"id": idA, "to": nil, "clear_to": true}, ""},
	} {
		text, isErr := call(t, cs, "update_draft", c.args)
		if !isErr || !strings.Contains(text, c.want) {
			t.Errorf("%s: %q (isError %v), want an error with %q", c.name, text, isErr, c.want)
		}
	}
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("the backend was started: %v", calls)
	}
}

// Every failure of the update is a tool error that says the draft may be changed in part
// and that nothing was sent, and the run is not repeated; the failures of the read back
// say that the draft was updated. An answer that is not the result of the update is an error.
func TestEveryFailureOfAnUpdateDraftIsAToolError(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	update, err := b.DraftUpdate(idA, protoncmd.UpdateSpec{Body: "b"})
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"id": idA, "body": "b"}
	for code, want := range map[int]string{1: "invalid use", 2: "not signed in", 3: "no such message", 4: "ambiguous", 5: "could not reach", 6: "confirmation policy", 7: "internal error", 8: "unsupported", 9: "did not confirm", 130: "interrupted", 99: "unknown code"} {
		f := fakebackend.New(t, fakebackend.Run{Argv: update.Argv, Stderr: "Error: boom\n", Exit: code})
		wantError(t, connect(t, f, t.TempDir()), "update_draft", args, want, "boom", "nothing was sent", idA, "get_message")
		if n := len(f.Calls(t)); n != 1 {
			t.Errorf("exit %d: %d runs, a failed update must not be repeated or read back", code, n)
		}
	}
	res := func(action, kind, count, dryRun, ids string) string {
		return fmt.Sprintf(`{"action":%q,"count":%s,"dry_run":%s,"kind":%q,"ids":%s}`, action, count, dryRun, kind, ids)
	}
	for name, out := range map[string]string{
		"empty":       "",
		"text":        "done\n",
		"a dry run":   res("updated", "draft", "1", "true", `["`+idA+`"]`),
		"a save":      res("saved", "draft", "1", "false", `["`+idA+`"]`),
		"a message":   res("updated", "message", "1", "false", `["`+idA+`"]`),
		"another id":  res("updated", "draft", "1", "false", `["`+idB+`"]`),
		"two ids":     res("updated", "draft", "2", "false", `["`+idA+`","`+idB+`"]`),
		"no id":       res("updated", "draft", "1", "false", `[]`),
		"a bad count": res("updated", "draft", "-1", "false", `["`+idA+`"]`),
	} {
		f := fakebackend.New(t, fakebackend.Run{Argv: update.Argv, Stdout: out})
		wantError(t, connect(t, f, t.TempDir()), "update_draft", args, "nothing was sent")
		if n := len(f.Calls(t)); n != 1 {
			t.Errorf("%s: %d runs", name, n)
		}
	}
	// The update worked (the recorded update of the body of the second reply draft) and the read back did not.
	recorded := stage6Runs(t)
	i := slices.IndexFunc(recorded, func(r fakebackend.Run) bool {
		return r.Argv[1] == "drafts" && slices.Contains(r.Argv, "--body=-") && r.Argv[len(r.Argv)-1] == fullIDOf(5)
	})
	if i < 0 {
		t.Fatal("the recording has no update of the body of the reply draft")
	}
	done := recorded[i]
	readOfFive, _ := b.Get(fullIDOf(5))
	five := map[string]any{"id": fullIDOf(5), "body": "b"}
	for name, r := range map[string]fakebackend.Run{
		"exit 3":         {Argv: readOfFive, Stderr: "Error: gone\n", Exit: 3},
		"another id":     {Argv: readOfFive, Stdout: readOf(idB, "id-1", "me@example.test", nil, nil, nil)},
		"no sender":      {Argv: readOfFive, Stdout: readOf(fullIDOf(5), "id-1", "", nil, nil, nil)},
		"not a message":  {Argv: readOfFive, Stdout: `[]`},
		"unreadable out": {Argv: readOfFive, Stdout: "text"},
	} {
		f := fakebackend.New(t, done, r)
		wantError(t, connect(t, f, t.TempDir()), "update_draft", five, "the draft "+fullIDOf(5)+" was updated", "get_message")
		if v := verbs(f.Calls(t)); !slices.Equal(v, []string{"drafts update", "messages get"}) {
			t.Errorf("%s: runs %v", name, v)
		}
	}
}

// An update with every field passes every field, the body on stdin and nothing of it in
// an argument. The backend refuses the one run that the fake knows (exit 3, so the run is
// answered only when the whole argument list is the one the builder makes), which shows
// that the tool passed each field, and the refusal reaches the client.
func TestUpdateDraftPassesEveryFieldItIsGiven(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	spec := protoncmd.UpdateSpec{From: "me@example.test", To: []string{"a@example.test", "b@example.test"}, CC: []string{"c@example.test"}, BCC: []string{"d@example.test"},
		Subject: "Hello", Body: "Line one\nLine two", Attach: []string{"/data/one.pdf"}, Detach: []string{"old.txt", fullIDOf(9)}}
	update, err := b.DraftUpdate(idA, spec)
	if err != nil {
		t.Fatal(err)
	}
	f := fakebackend.New(t, fakebackend.Run{Argv: update.Argv, Stderr: "Error: boom\n", Exit: 4})
	cs := connect(t, f, t.TempDir())
	wantError(t, cs, "update_draft", map[string]any{"id": idA, "from": spec.From, "to": spec.To, "cc": spec.CC, "bcc": spec.BCC,
		"subject": spec.Subject, "body": spec.Body, "attachments": spec.Attach, "remove_attachments": spec.Detach}, "boom", "ambiguous")
	calls := f.Calls(t)
	if len(calls) != 1 || calls[0].Stdin != spec.Body {
		t.Fatalf("calls = %+v", calls)
	}
	for _, a := range calls[0].Argv {
		if strings.Contains(a, "Line one") {
			t.Errorf("the body is in an argument: %v", calls[0].Argv)
		}
	}
	for _, want := range []string{"--from=me@example.test", "--to=a@example.test", "--to=b@example.test", "--cc=c@example.test", "--bcc=d@example.test", "--subject=Hello",
		"--attach=/data/one.pdf", "--detach=old.txt", "--detach=" + fullIDOf(9)} {
		if !slices.Contains(calls[0].Argv, want) {
			t.Errorf("argv lacks %s: %v", want, calls[0].Argv)
		}
	}
}

// What the descriptions promise: for update_draft what is replaced, what is kept, that it
// adds no signature, that the subject of a reply draft takes it out of its thread and that it
// sends nothing; for the two saves that Proton adds the signature unless it is told not to.
// It is not open-world, and it is destructive because it overwrites the body.
func TestTheDescriptionsOfTheDraftToolsSayWhatAnUpdateAndTheSignatureDo(t *testing.T) {
	cs := connect(t, fakebackend.New(t), t.TempDir())
	list, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	signature := "Without no_signature Proton adds the signature of the sending address to the draft, and Proton's footer"
	want := map[string][]string{
		"update_draft": {"a field that is not given is not changed", "a call that gives none is refused", "are replaced, not added to",
			"replaces the whole text of the draft, including the quoted original of a reply and any signature", "An update adds no signature",
			"stored as plain text: for an HTML draft this loses the formatting", "an empty list is refused",
			"Changing the subject of a reply draft takes it out of the thread of the message it answers", "Nothing is sent: send the draft with send_draft",
			"remove_attachments removes attachments by file name or id"},
		"save_draft":       {signature, "no_signature true"},
		"save_reply_draft": {signature, "no_signature true"},
	}
	seen := 0
	for _, tool := range list.Tools {
		for _, w := range want[tool.Name] {
			if !strings.Contains(tool.Description, w) {
				t.Errorf("the description of %s lacks %q", tool.Name, w)
			}
		}
		if _, ok := want[tool.Name]; ok {
			seen++
		}
		raw, _ := json.Marshal(tool.InputSchema)
		switch tool.Name {
		case "update_draft":
			for _, w := range []string{"any address list_addresses shows", "connected external address such as Gmail", "name+tag@domain form of one of them", "absent leaves the sender as it is"} {
				if !strings.Contains(string(raw), w) {
					t.Errorf("the description of from in update_draft lacks %q: %s", w, raw)
				}
			}
			a := tool.Annotations
			if a == nil || a.ReadOnlyHint || a.DestructiveHint == nil || !*a.DestructiveHint || a.OpenWorldHint == nil || *a.OpenWorldHint {
				t.Errorf("update_draft annotations = %+v, want destructive and not open-world", a)
			}
		case "send_message", "reply_to_message", "send_draft":
			if strings.Contains(string(raw), "no_signature") || strings.Contains(tool.Description, "no_signature") {
				t.Errorf("%s mentions no_signature", tool.Name)
			}
		}
	}
	if seen != len(want) {
		t.Errorf("%d of %d tools found", seen, len(want))
	}
}
