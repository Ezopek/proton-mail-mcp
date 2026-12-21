package server_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
)

// The ids of the stage-4 recording, as the tests use them. id-1 is the address id
// of the account's address and stays as it is: it is what --from carries.
//
//	id-2  the received message whose Reply-To is not its From (from user-2, address_id id-1)
//	id-4  the received message that arrived on a +tag form (to user-3, address_id id-1)
//	id-6  the reply draft to id-2 made with no sender given (to user-1)
//	id-7  the reply draft to id-2 made with --from=id-1 (to user-1)
//	id-8  the plain draft made by "drafts create"
//	id-9  the reply draft to id-4 made with --from=id-1 (from user-1)
var parentID, plusParentID, plainReplyID, replyDraftID, plainDraftID, plusReplyID = fullIDOf(2), fullIDOf(4), fullIDOf(6), fullIDOf(7), fullIDOf(8), fullIDOf(9)

// stage4Runs reads the set recorded for stage 4 (fifteen runs), with the placeholders
// of messages and drafts (id-2 to id-9) replaced by full synthetic ids.
func stage4Runs(t *testing.T) []fakebackend.Run {
	t.Helper()
	runs := recordedRuns(t, "recorded-stage4", 2, 9)
	if len(runs) != 15 {
		t.Fatalf("the stage-4 set has %d runs, want 15", len(runs))
	}
	return runs
}

// answer is what send_message, reply_to_message and save_reply_draft return.
type answer struct {
	Action string
	ID     string
	From   string
	To     []string
	CC     []string
	BCC    []string
}

func answerOf(t *testing.T, text string) answer {
	t.Helper()
	var a answer
	if err := json.Unmarshal([]byte(text), &a); err != nil {
		t.Fatalf("not an answer: %v\n%s", err, text)
	}
	// Every one of the six fields is always there, the lists as arrays.
	if m := decode(t, text); len(m) != 6 || m["to"] == nil || m["cc"] == nil || m["bcc"] == nil {
		t.Fatalf("the answer has %d fields, want 6 with all three lists: %s", len(m), text)
	}
	return a
}

// verbs are the commands of calls, as "messages reply", "drafts send".
func verbs(calls []fakebackend.Call) []string {
	var v []string
	for _, c := range calls {
		v = append(v, c.Argv[1]+" "+c.Argv[2])
	}
	return v
}

// idOf is the one id a call is about: the last argument.
func idOf(c fakebackend.Call) string { return c.Argv[len(c.Argv)-1] }

// except is runs without those that satisfy drop.
func except(runs []fakebackend.Run, drop func(fakebackend.Run) bool) []fakebackend.Run {
	var out []fakebackend.Run
	for _, r := range runs {
		if !drop(r) {
			out = append(out, r)
		}
	}
	return out
}

// isRun says whether r is the run of the command "mail <group> <verb>" on id.
func isRun(r fakebackend.Run, group, verb, id string) bool {
	return len(r.Argv) > 3 && r.Argv[1] == group && r.Argv[2] == verb && r.Argv[len(r.Argv)-1] == id
}

// recorded is the one run of the stage-4 set that is "mail <group> <verb>" on id.
func recorded(t *testing.T, runs []fakebackend.Run, group, verb, id string) fakebackend.Run {
	t.Helper()
	for _, r := range runs {
		if isRun(r, group, verb, id) {
			return r
		}
	}
	t.Fatalf("no recorded run %s %s %s", group, verb, id)
	return fakebackend.Run{}
}

// neverFromTheHeader checks that no reply a tool started lacks --from: with no
// sender the backend works the sender out from X-Original-To, which whoever wrote
// the message may have chosen, so the server always names the address id. It reads
// the argument lists of the calls. "messages get" prints no headers, so an
// X-Original-To cannot be recorded, and the backend's own choice of sender without
// --from comes from reading its source (docs/decisions.md, F14), not from a
// recording. What the recording shows is the server's side: the reply carries the
// address_id of the message it read, and the draft made with it is from that address,
// also for a message that arrived on a +tag form (the test of that case).
func neverFromTheHeader(t *testing.T, calls []fakebackend.Call, wantFrom string) {
	t.Helper()
	for _, c := range calls {
		if c.Argv[1] == "messages" && c.Argv[2] == "reply" && !slices.Contains(c.Argv, "--from="+wantFrom) {
			t.Errorf("a reply without --from=%s: %v", wantFrom, c.Argv)
		}
	}
}

// The first case of the audit: the parent's Reply-To is not its sender. The recorded
// parent is from user-2; its reply draft, read back, is to user-1, which is the
// Reply-To address. The tool returns user-1, not the sender, and the reply leaves
// from the address the parent arrived on (its address_id id-1), which the server
// read from the parent and passed as --from.
func TestAReplyGoesToTheReplyToAddressAndLeavesFromTheAddressID(t *testing.T) {
	f := fakebackend.New(t, stage4Runs(t)...)
	cs := connect(t, f, t.TempDir())
	parent := decode(t, ok(t, cs, "get_message", map[string]any{"id": parentID, "render": "html"}))
	if parent["from"].(map[string]any)["Address"] != "user-2@example.test" {
		t.Fatalf("the recorded parent is not from user-2: %v", parent["from"])
	}
	before := len(f.Calls(t))

	got := answerOf(t, ok(t, cs, "reply_to_message", map[string]any{"id": parentID, "body": "Synthetic reply."}))
	if got.Action != "sent" || got.ID != replyDraftID || got.From != "user-1@example.test" ||
		!slices.Equal(got.To, []string{"user-1@example.test"}) || len(got.CC) != 0 || len(got.BCC) != 0 {
		t.Errorf("answer = %+v, want the reply sent to the Reply-To placeholder user-1 and not to the sender user-2", got)
	}
	calls := f.Calls(t)[before:]
	if v := verbs(calls); !slices.Equal(v, []string{"messages get", "messages reply", "messages get", "drafts send"}) {
		t.Fatalf("started %v, want the read of the parent, the reply draft, the read of that draft and the send of it", v)
	}
	if idOf(calls[0]) != parentID || idOf(calls[1]) != parentID || idOf(calls[2]) != replyDraftID || idOf(calls[3]) != replyDraftID {
		t.Errorf("the calls are about %s %s %s %s", idOf(calls[0]), idOf(calls[1]), idOf(calls[2]), idOf(calls[3]))
	}
	for _, want := range []string{"--from=id-1", "--draft=true", "--html=false", "--body=-"} {
		if !slices.Contains(calls[1].Argv, want) {
			t.Errorf("the reply lacks %s: %v", want, calls[1].Argv)
		}
	}
	if calls[1].Stdin != "Synthetic reply." {
		t.Errorf("the body on stdin = %q", calls[1].Stdin)
	}
	neverFromTheHeader(t, f.Calls(t), "id-1")
	// The recorded run of the reply with no sender is the one the server never starts.
	for _, c := range f.Calls(t) {
		if idOf(c) == plainReplyID {
			t.Errorf("the reply draft that was made with no sender was used: %v", c.Argv)
		}
	}
}

// save_reply_draft shows the same recipients and sends nothing.
func TestSaveReplyDraftReturnsTheRecipientsAndSendsNothing(t *testing.T) {
	f := fakebackend.New(t, stage4Runs(t)...)
	cs := connect(t, f, t.TempDir())
	got := answerOf(t, ok(t, cs, "save_reply_draft", map[string]any{"id": parentID, "body": "Synthetic reply."}))
	if got.Action != "saved" || got.ID != replyDraftID || got.From != "user-1@example.test" || !slices.Equal(got.To, []string{"user-1@example.test"}) {
		t.Errorf("answer = %+v", got)
	}
	if v := verbs(f.Calls(t)); !slices.Equal(v, []string{"messages get", "messages reply", "messages get"}) {
		t.Errorf("started %v: the parent, the draft and the read of it, and no send", v)
	}
	neverFromTheHeader(t, f.Calls(t), "id-1")
}

// The second case of the audit: the message arrived on a +tag form of the account's
// address. The recorded parent (id-4) has the +tag placeholder user-3 in its "to" and
// the address_id id-1; in the recorded address list id-1 is the address user-1. The
// tools must pass --from=<that address_id> and answer with the address it names,
// never with the +tag form. The recording shows that for the reply draft the backend
// made with --from=id-1 (id-9, from user-1); that the backend without --from would
// choose the +tag form is from its source (docs/decisions.md, F14), not from a recording.
func TestAReplyToAPlusTagMessageLeavesFromTheAddressTheAddressIDNames(t *testing.T) {
	runs := stage4Runs(t)
	var parent struct {
		AddressID string `json:"address_id"`
		To        []struct{ Address string }
	}
	if err := json.Unmarshal([]byte(recorded(t, runs, "messages", "get", plusParentID).Stdout), &parent); err != nil || len(parent.To) != 1 {
		t.Fatalf("the recorded +tag parent is not readable: %v %+v", err, parent)
	}
	var list struct {
		Addresses []struct{ ID, Email string }
	}
	for _, r := range runs {
		if slices.Contains(r.Argv, "addresses") && slices.Contains(r.Argv, "list") {
			if err := json.Unmarshal([]byte(r.Stdout), &list); err != nil {
				t.Fatal(err)
			}
		}
	}
	var named string
	for _, a := range list.Addresses {
		if a.ID == parent.AddressID {
			named = a.Email
		}
	}
	plus := parent.To[0].Address
	if parent.AddressID == "" || named == "" || plus == named || plus != "user-3@example.test" || named != "user-1@example.test" {
		t.Fatalf("the recording does not show a +tag parent: address_id %q names %q, the parent's to is %q", parent.AddressID, named, plus)
	}
	for _, tool := range []string{"reply_to_message", "save_reply_draft"} {
		f := fakebackend.New(t, runs...)
		cs := connect(t, f, t.TempDir())
		got := answerOf(t, ok(t, cs, tool, map[string]any{"id": plusParentID, "body": "Synthetic reply."}))
		if got.ID != plusReplyID || got.From != named || got.From == plus {
			t.Errorf("%s: answer = %+v, want a draft from %s (the address of address_id %s) and not from %s", tool, got, named, parent.AddressID, plus)
		}
		calls := f.Calls(t)
		if len(calls) < 2 || verbs(calls)[0] != "messages get" || verbs(calls)[1] != "messages reply" ||
			idOf(calls[0]) != plusParentID || idOf(calls[1]) != plusParentID {
			t.Fatalf("%s: started %v, want the read of the +tag parent and then its reply draft", tool, verbs(calls))
		}
		if !slices.Contains(calls[1].Argv, "--from="+parent.AddressID) {
			t.Errorf("%s: the reply lacks --from=%s: %v", tool, parent.AddressID, calls[1].Argv)
		}
		for _, c := range calls {
			if slices.Contains(c.Argv, "--from="+plus) {
				t.Errorf("%s: the reply was made from the +tag form: %v", tool, c.Argv)
			}
		}
		neverFromTheHeader(t, calls, parent.AddressID)
	}
}

// A sender that is given is passed as it is and the message is not read first.
func TestAGivenSenderIsPassedAndTheParentIsNotRead(t *testing.T) {
	f := fakebackend.New(t, stage4Runs(t)...)
	cs := connect(t, f, t.TempDir())
	got := answerOf(t, ok(t, cs, "reply_to_message", map[string]any{"id": parentID, "body": "Synthetic reply.", "from": "id-1"}))
	if got.ID != replyDraftID || got.From != "user-1@example.test" {
		t.Errorf("answer = %+v", got)
	}
	if v := verbs(f.Calls(t)); !slices.Equal(v, []string{"messages reply", "messages get", "drafts send"}) {
		t.Errorf("started %v, want no read of the parent", v)
	}
	neverFromTheHeader(t, f.Calls(t), "id-1")
}

func TestSendMessageGoesThroughADraftAndReturnsItsAddresses(t *testing.T) {
	f := fakebackend.New(t, stage4Runs(t)...)
	cs := connect(t, f, t.TempDir())
	got := answerOf(t, ok(t, cs, "send_message", map[string]any{"to": []string{"user-1@example.test"}, "subject": "name-6", "body": "Synthetic message body."}))
	if got.Action != "sent" || got.ID != plainDraftID || got.From != "user-1@example.test" || !slices.Equal(got.To, []string{"user-1@example.test"}) {
		t.Errorf("answer = %+v", got)
	}
	calls := f.Calls(t)
	if v := verbs(calls); !slices.Equal(v, []string{"drafts create", "messages get", "drafts send"}) {
		t.Fatalf("started %v, want a draft made, read and sent, and no \"messages send\"", v)
	}
	if calls[0].Stdin != "Synthetic message body." || idOf(calls[1]) != plainDraftID || idOf(calls[2]) != plainDraftID {
		t.Errorf("stdin %q, read %s, sent %s", calls[0].Stdin, idOf(calls[1]), idOf(calls[2]))
	}
}

// readOf is a synthetic read of a message in the shape the backend prints
// (docs/decisions.md, F4), with a display name that is not the address.
func readOf(id, addressID, from string, to, cc, bcc []string) string {
	person := func(a string) map[string]any { return map[string]any{"Address": a, "Name": "Display Name Of " + a} }
	list := func(as []string) []any {
		out := []any{}
		for _, a := range as {
			out = append(out, person(a))
		}
		return out
	}
	b, _ := json.Marshal(map[string]any{"id": id, "address_id": addressID, "from": person(from), "to": list(to), "cc": list(cc), "bcc": list(bcc)})
	return string(b)
}

// The tools pass what they are given, and answer with the addresses of the draft as
// it was read back: addresses only, never a display name, and all three lists.
func TestSendAndReplyPassWhatTheyAreGivenAndAnswerWithTheDraft(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	spec := protoncmd.SendSpec{From: "me@example.test", To: []string{"a@example.test", "b@example.test"}, CC: []string{"c@example.test"},
		BCC: []string{"d@example.test"}, Subject: "Hello", Body: "Line one\nLine two", Attach: []string{"/data/one.pdf", "/data/two.txt"}}
	create, _ := b.DraftCreate(spec)
	rep, _ := b.ReplyDraft(idA, protoncmd.ReplySpec{From: "me@example.test", Body: "Answer", Attach: []string{"/data/one.pdf"}, Everyone: true})
	d1, d2 := fullIDOf(7), fullIDOf(8)
	read1, _ := b.Get(d1)
	read2, _ := b.Get(d2)
	send1, _ := b.DraftSend(d1)
	send2, _ := b.DraftSend(d2)
	made := func(action, kind, id string) string {
		return fmt.Sprintf(`{"action":%q,"count":1,"dry_run":false,"kind":%q,"ids":[%q],"name":"Hello"}`, action, kind, id)
	}
	f := fakebackend.New(t,
		fakebackend.Run{Argv: create.Argv, Stdout: made("created", "draft", d1)},
		fakebackend.Run{Argv: read1, Stdout: readOf(d1, "id-1", "me@example.test", spec.To, spec.CC, spec.BCC)},
		fakebackend.Run{Argv: send1, Stdout: made("sent", "message", d1)},
		fakebackend.Run{Argv: rep.Argv, Stdout: made("saved", "draft", d2)},
		fakebackend.Run{Argv: read2, Stdout: readOf(d2, "id-1", "me@example.test", []string{"x@example.test", "y@example.test"}, []string{"z@example.test"}, nil)},
		fakebackend.Run{Argv: send2, Stdout: made("sent", "message", d2)},
	)
	cs := connect(t, f, t.TempDir())
	text := ok(t, cs, "send_message", map[string]any{"from": spec.From, "to": spec.To, "cc": spec.CC, "bcc": spec.BCC,
		"subject": spec.Subject, "body": spec.Body, "attachments": spec.Attach})
	got := answerOf(t, text)
	if got.ID != d1 || got.From != "me@example.test" || !slices.Equal(got.To, spec.To) || !slices.Equal(got.CC, spec.CC) || !slices.Equal(got.BCC, spec.BCC) {
		t.Errorf("send answer = %+v", got)
	}
	text2 := ok(t, cs, "reply_to_message", map[string]any{"id": idA, "from": "me@example.test", "body": "Answer", "all": true, "attachments": []string{"/data/one.pdf"}})
	got = answerOf(t, text2)
	if got.ID != d2 || !slices.Equal(got.To, []string{"x@example.test", "y@example.test"}) || !slices.Equal(got.CC, []string{"z@example.test"}) || len(got.BCC) != 0 {
		t.Errorf("reply answer = %+v", got)
	}
	if strings.Contains(text+text2, "Display Name") {
		t.Errorf("a display name reached the answer: %s %s", text, text2)
	}
	calls := f.Calls(t)
	if v := verbs(calls); !slices.Equal(v, []string{"drafts create", "messages get", "drafts send", "messages reply", "messages get", "drafts send"}) {
		t.Fatalf("started %v", v)
	}
	if calls[0].Stdin != spec.Body || calls[3].Stdin != "Answer" {
		t.Errorf("bodies %q %q", calls[0].Stdin, calls[3].Stdin)
	}
	for _, want := range []string{"--from=me@example.test", "--to=a@example.test", "--to=b@example.test", "--cc=c@example.test", "--bcc=d@example.test", "--subject=Hello", "--attach=/data/one.pdf", "--attach=/data/two.txt"} {
		if !slices.Contains(calls[0].Argv, want) {
			t.Errorf("the draft argv lacks %s: %v", want, calls[0].Argv)
		}
	}
	for _, want := range []string{"--from=me@example.test", "--everyone=true", "--draft=true", "--attach=/data/one.pdf"} {
		if !slices.Contains(calls[3].Argv, want) {
			t.Errorf("the reply argv lacks %s: %v", want, calls[3].Argv)
		}
	}
}

// Whatever the send of a draft does when it fails, the tools never send twice, and
// an unknown outcome names the draft and says what to do: look in Sent and Drafts;
// a draft still in Drafts was not sent, and the retry is send_draft with its id.
// The failures are synthetic error cases: the recorded answers make the draft and
// read it, and the send of it fails.
func TestAnUnknownOutcomeOfASendNamesTheDraft(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	for _, tool := range []struct {
		name  string
		args  map[string]any
		draft string
	}{
		{"send_message", map[string]any{"to": []string{"user-1@example.test"}, "subject": "name-6", "body": "Synthetic message body."}, plainDraftID},
		{"reply_to_message", map[string]any{"id": parentID, "body": "Synthetic reply."}, replyDraftID},
	} {
		send, _ := b.DraftSend(tool.draft)
		for _, c := range []struct {
			name string
			run  fakebackend.Run
		}{
			{"exit 5", fakebackend.Run{Stderr: "Error: timeout\n", Exit: 5}},
			{"exit 7", fakebackend.Run{Stderr: "Error: odd\n", Exit: 7}},
			{"exit 9", fakebackend.Run{Stderr: "Error: no answer\n", Exit: 9}},
			{"interrupted", fakebackend.Run{Exit: 130}},
			{"unlisted code", fakebackend.Run{Exit: 99}},
			{"unreadable success", fakebackend.Run{Stdout: "sent\n"}},
			{"not one message", fakebackend.Run{Stdout: `{"action":"sent","count":2,"dry_run":false,"kind":"message","ids":["a","b"]}`}},
			{"another message", fakebackend.Run{Stdout: fmt.Sprintf(`{"action":"sent","count":1,"dry_run":false,"kind":"message","ids":[%q]}`, idB)}},
		} {
			runs := stage4Runs(t)
			runs = except(runs, func(r fakebackend.Run) bool { return isRun(r, "drafts", "send", tool.draft) })
			c.run.Argv = send
			f := fakebackend.New(t, append(runs, c.run)...)
			text, isErr := call(t, connect(t, f, t.TempDir()), tool.name, tool.args)
			if !isErr {
				t.Fatalf("%s, %s: not an error: %s", tool.name, c.name, text)
			}
			for _, want := range []string{"may have been sent", "check Sent and Drafts", tool.draft, "if it is still in Drafts it was not sent", "the retry is send_draft with that id"} {
				if !strings.Contains(text, want) {
					t.Errorf("%s, %s: error %q lacks %q", tool.name, c.name, text, want)
				}
			}
			sends := 0
			for _, v := range verbs(f.Calls(t)) {
				if v == "drafts send" {
					sends++
				}
				if v == "messages send" {
					t.Errorf("%s, %s: a one-shot send was started", tool.name, c.name)
				}
			}
			if sends != 1 {
				t.Errorf("%s, %s: %d sends, a failed send must not be retried", tool.name, c.name, sends)
			}
		}
		// A failure that was decided before the request is a plain error, and says
		// that the draft is still there.
		runs := except(stage4Runs(t), func(r fakebackend.Run) bool { return isRun(r, "drafts", "send", tool.draft) })
		f := fakebackend.New(t, append(runs, fakebackend.Run{Argv: send, Stderr: "Error: no such draft\n", Exit: 3})...)
		text, _ := call(t, connect(t, f, t.TempDir()), tool.name, tool.args)
		for _, want := range []string{"no such draft", "nothing was sent", tool.draft, "stays in Drafts"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s exit 3: %q lacks %q", tool.name, text, want)
			}
		}
		if strings.Contains(text, "may have been sent") {
			t.Errorf("%s exit 3 is not an unknown outcome: %s", tool.name, text)
		}
	}
}

// A failure before the send never sends: the message is not read, the draft is not
// made, the draft is not read, or what was read is not the draft. Each stops the tool
// at that step, and from the draft on says that the draft is left in Drafts.
func TestNothingIsSentWhenAStepBeforeTheSendFails(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	parentRead, _ := b.Get(parentID)
	draftRead, _ := b.Get(replyDraftID)
	args := map[string]any{"id": parentID, "body": "Synthetic reply."}
	reply := func(runs ...fakebackend.Run) *fakebackend.Fake {
		return fakebackend.New(t, append(except(stage4Runs(t), func(r fakebackend.Run) bool {
			return isRun(r, "messages", "get", parentID) || isRun(r, "messages", "get", replyDraftID)
		}), runs...)...)
	}
	good := recorded(t, stage4Runs(t), "messages", "get", replyDraftID).Stdout
	parentOut := recorded(t, stage4Runs(t), "messages", "get", parentID).Stdout
	for _, c := range []struct {
		name  string
		runs  []fakebackend.Run
		tools []string
		want  []string
		// calls is how many runs were started
		calls int
	}{
		{"the parent cannot be read", []fakebackend.Run{{Argv: parentRead, Stderr: "Error: nope\n", Exit: 3}}, []string{"reply_to_message", "save_reply_draft"}, []string{"nope"}, 1},
		{"the parent has no address_id", []fakebackend.Run{{Argv: parentRead, Stdout: strings.Replace(parentOut, `"address_id": "id-1"`, `"address_id": ""`, 1)}}, []string{"reply_to_message", "save_reply_draft"}, []string{"no address_id", "give from"}, 1},
		{"the parent is another message", []fakebackend.Run{{Argv: parentRead, Stdout: strings.Replace(parentOut, parentID, fullIDOf(9), 1)}}, []string{"reply_to_message"}, []string{"not that message"}, 1},
		{"the draft cannot be read", []fakebackend.Run{recorded(t, stage4Runs(t), "messages", "get", parentID), {Argv: draftRead, Stderr: "Error: late\n", Exit: 5}},
			[]string{"reply_to_message", "save_reply_draft"}, []string{"could not reach", "nothing was sent", replyDraftID, "stays in Drafts"}, 3},
		{"the draft has no sender", []fakebackend.Run{recorded(t, stage4Runs(t), "messages", "get", parentID), {Argv: draftRead, Stdout: strings.Replace(good, `"Address": "user-1@example.test"`, `"Address": ""`, 1)}},
			[]string{"reply_to_message"}, []string{"not that message with a sender", replyDraftID}, 3},
		{"the draft is another message", []fakebackend.Run{recorded(t, stage4Runs(t), "messages", "get", parentID), {Argv: draftRead, Stdout: strings.ReplaceAll(good, replyDraftID, plainReplyID)}},
			[]string{"reply_to_message"}, []string{"not that message with a sender"}, 3},
	} {
		for _, tool := range c.tools {
			f := reply(c.runs...)
			text, isErr := call(t, connect(t, f, t.TempDir()), tool, args)
			if !isErr {
				t.Fatalf("%s, %s: not an error: %s", tool, c.name, text)
			}
			for _, want := range c.want {
				if !strings.Contains(text, want) {
					t.Errorf("%s, %s: error %q lacks %q", tool, c.name, text, want)
				}
			}
			calls := f.Calls(t)
			if len(calls) != c.calls || slices.Contains(verbs(calls), "drafts send") {
				t.Errorf("%s, %s: started %v, want %d runs and no send", tool, c.name, verbs(calls), c.calls)
			}
		}
	}

	// The draft of a send_message that cannot be made, or made and not read.
	sendArgs := map[string]any{"to": []string{"user-1@example.test"}, "subject": "name-6", "body": "Synthetic message body."}
	var create fakebackend.Run
	for _, r := range stage4Runs(t) {
		if len(r.Argv) > 2 && r.Argv[1] == "drafts" && r.Argv[2] == "create" {
			create = r
		}
	}
	f := fakebackend.New(t, fakebackend.Run{Argv: create.Argv, Stderr: "Error: refused\n", Exit: 2})
	wantError(t, connect(t, f, t.TempDir()), "send_message", sendArgs, "not signed in", "refused")
	if v := verbs(f.Calls(t)); !slices.Equal(v, []string{"drafts create"}) {
		t.Errorf("started %v", v)
	}
	read, _ := b.Get(plainDraftID)
	f = fakebackend.New(t, create, fakebackend.Run{Argv: read, Stderr: "Error: late\n", Exit: 5})
	wantError(t, connect(t, f, t.TempDir()), "send_message", sendArgs, "could not reach", "nothing was sent", plainDraftID, "stays in Drafts")
	if v := verbs(f.Calls(t)); !slices.Equal(v, []string{"drafts create", "messages get"}) {
		t.Errorf("started %v, want no send", v)
	}
}

// What the descriptions tell the model, which is all it has to go on: who a reply
// goes to and from where, to show the recipients before a reply with an attachment, and
// what to do when the outcome of a send is unknown.
func TestTheDescriptionsSayWhoAReplyGoesToAndWhatToDoAfterAnUnknownOutcome(t *testing.T) {
	cs := connect(t, fakebackend.New(t), t.TempDir())
	list, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"reply_to_message": {"Reply-To address of the message when it has one, otherwise to its sender", "from Sent goes to the message's original recipients",
			"never from a plus alias", "give from", "call save_reply_draft first and show the recipients it returns", "check Sent and Drafts", "if the draft is still in Drafts it was not sent", "the retry is send_draft with that id"},
		"save_reply_draft": {"Reply-To address of the message when it has one, otherwise to its sender", "from Sent goes to the message's original recipients",
			"never from a plus alias", "give from", "show the recipients this tool returns"},
		"send_message": {"check Sent and Drafts", "if the draft is still in Drafts it was not sent", "the retry is send_draft with that id"},
		"send_draft":   {"check Sent and Drafts", "if the draft is still in Drafts it was not sent", "the retry is send_draft with that id"},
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
		if tool.Name == "send_message" || tool.Name == "save_draft" {
			raw, _ := json.Marshal(tool.InputSchema)
			for _, w := range []string{"any address list_addresses shows", "connected external address such as Gmail", "name+tag@domain form of one of them", "absent is the primary address"} {
				if !strings.Contains(string(raw), w) {
					t.Errorf("the description of from in %s lacks %q: %s", tool.Name, w, raw)
				}
			}
		}
		if tool.Name == "reply_to_message" || tool.Name == "save_reply_draft" {
			raw, _ := json.Marshal(tool.InputSchema)
			for _, w := range []string{"absent is the address the message arrived on", "plus alias", "only when given here"} {
				if !strings.Contains(string(raw), w) {
					t.Errorf("the description of from in %s lacks %q: %s", tool.Name, w, raw)
				}
			}
		}
	}
	if seen != len(want) {
		t.Errorf("%d of %d tools found", seen, len(want))
	}
}
