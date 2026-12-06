package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/fixtures"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
)

// Synthetic: the ids of the messages of a stage-3 run (full message ids), and the
// conversations they are in.
var (
	draft0   = offlineID("c3ludGgtZHJhZnQtMDAwMS1hYmNkZWZnaGlqaw")
	sent3    = offlineID("c3ludGgtc2VudC0wMDAzLWFiY2RlZmdoaWpr")
	replyDr1 = offlineID("c3ludGgtcmVwbHktMDAwNC1hYmNkZWZnaGlq")
	replyDr2 = offlineID("c3ludGgtcmVwbHktMDAwNS1hYmNkZWZnaGlq")
)

const (
	thread  = "c3ludGgtdGhyZWFkLTAwMDEtYWJjZGVmZ2hpag=="
	thread2 = "c3ludGgtdGhyZWFkLTAwMDItYWJjZGVmZ2hpag=="
)

// draftResult is what "drafts create" and "messages reply --draft" print.
func draftResult(action, name string, id string) string {
	b, _ := json.Marshal(map[string]any{"action": action, "count": 1, "dry_run": false, "ids": []string{id}, "kind": "draft", "name": name})
	return string(b)
}

// threadMessage is a message read in full, in the conversation conv.
func threadMessage(id, conv string) string {
	return `{"id":"` + id + `","conversation_id":"` + conv + `","subject":"` + subject + `","from":{"Name":"Dana Synthetic","Address":"` + person +
		`"},"to":[{"Name":"Dana Synthetic","Address":"` + person + `"}],"cc":[],"bcc":[],"body":"` + secretBody + `","mime_type":"text/plain","attachments":[]}`
}

// stageThreeRuns is what the fake answers to a stage-3 recording, in the order
// the recorder runs it.
func stageThreeRuns(t *testing.T, b protoncmd.Builder, tmp string) []fakebackend.Run {
	t.Helper()
	attach := filepath.Join(tmp, "any")
	create, _ := b.DraftCreate(protoncmd.SendSpec{To: []string{person}, Subject: subject + " draft", Body: draftBody, Attach: []string{attach}})
	send, _ := b.Send(protoncmd.SendSpec{To: []string{person}, Subject: subject, Body: sentBody, Attach: []string{attach}})
	reply1, _ := b.ReplyDraft(sent3, protoncmd.ReplySpec{Body: replyBody, Attach: []string{attach}})
	reply2, _ := b.ReplyDraft(sent3, protoncmd.ReplySpec{Body: replyBody, Attach: []string{attach}, Everyone: true})
	get := func(id string) []string { a, _ := b.Get(id); return a }
	draftSend, _ := b.DraftSend(replyDr1)
	return []fakebackend.Run{
		{Argv: b.Addresses(), Stdout: addressList},
		{Argv: create.Argv, Stdout: draftResult("created", subject+" draft", draft0)},
		{Argv: send.Argv, Stdout: result("sent", sent3)},
		{Argv: reply1.Argv, Stdout: draftResult("saved", "Re: "+subject, replyDr1)},
		{Argv: reply2.Argv, Stdout: draftResult("saved", "Re: "+subject, replyDr2)},
		{Argv: get(sent3), Stdout: threadMessage(sent3, thread)},
		{Argv: get(replyDr1), Stdout: threadMessage(replyDr1, thread)},
		{Argv: get(replyDr2), Stdout: threadMessage(replyDr2, thread)},
		{Argv: draftSend, Stdout: result("sent", replyDr1)},
		// The same argument list as the read of the draft before it was sent; the fake
		// answers it the same way, a test with another answer for it uses a wrapper.
	}
}

func stageThreeConfig(f *fakebackend.Fake, tmp, out string, progress *bytes.Buffer) Config {
	cfg := Config{Backend: f.Exe, Profile: "test-profile", Stage3: true, Out: out, TempDir: tmp, Rand: strings.NewReader(nonceBytes)}
	if progress != nil {
		cfg.Progress = progress
	}
	return cfg
}

func TestStageThreeMakesDraftsSendsOneAndRecordsThreadsThroughTheCommandMap(t *testing.T) {
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	b := protoncmd.Builder{Profile: "test-profile"}
	f := fakebackend.New(t, stageThreeRuns(t, b, tmp)...)
	var progress bytes.Buffer
	if err := Run(context.Background(), stageThreeConfig(f, tmp, out, &progress)); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	var words []string
	created := []string{draft0, sent3, replyDr1, replyDr2}
	var attachment string
	for _, c := range calls {
		stageOne(t, c.Argv, true)
		w := strings.Join(commandWords(c.Argv), " ")
		words = append(words, w)
		if !slices.Contains(c.Argv, "--profile=test-profile") {
			t.Errorf("the profile was not passed: %q", c.Argv)
		}
		// Whatever it acts on by id is something this run made.
		if i := slices.Index(c.Argv, "--"); i >= 0 {
			for _, id := range c.Argv[i+1:] {
				if !slices.Contains(created, id) {
					t.Errorf("%s acts on %q, which this run did not create", w, id)
				}
			}
		}
		for _, a := range c.Argv {
			if v, ok := strings.CutPrefix(a, "--attach="); ok {
				attachment = v
			}
			if strings.Contains(a, sentBody) || strings.Contains(a, replyBody) || strings.Contains(a, draftBody) {
				t.Errorf("a body is in argv: %q", c.Argv)
			}
		}
		wantStdin := map[string]string{"mail drafts create": draftBody, "mail messages send": sentBody, "mail messages reply": replyBody}[w]
		if c.Stdin != wantStdin {
			t.Errorf("%s: stdin %q, want %q", w, c.Stdin, wantStdin)
		}
	}
	want := []string{"mail settings addresses list", "mail drafts create", "mail messages send", "mail messages reply", "mail messages reply",
		"mail messages get", "mail messages get", "mail messages get", "mail drafts send", "mail messages get"}
	if !slices.Equal(words, want) {
		t.Errorf("runs:\n got %q\nwant %q", words, want)
	}
	// The first reply is a draft of a reply, the second too and to everyone; the
	// message sent and the reads are of this run's own messages, in this order.
	for i, c := range calls[3:5] {
		if !slices.Contains(c.Argv, "--draft=true") || slices.Contains(c.Argv, "--everyone=true") != (i == 1) || c.Argv[len(c.Argv)-1] != sent3 {
			t.Errorf("reply draft %d: %q", i, c.Argv)
		}
	}
	for i, id := range []string{sent3, replyDr1, replyDr2, replyDr1} {
		if got := []int{5, 6, 7, 9}[i]; calls[got].Argv[len(calls[got].Argv)-1] != id {
			t.Errorf("read %d is of %q, want %q", i, calls[got].Argv[len(calls[got].Argv)-1], id)
		}
	}
	if calls[8].Argv[len(calls[8].Argv)-1] != replyDr1 || slices.Contains(calls[8].Argv, "--everyone=true") {
		t.Errorf("the draft sent is not the first reply draft: %q", calls[8].Argv)
	}
	// The attachment is a file this run made in a directory of its own, removed afterwards.
	if filepath.Dir(filepath.Dir(attachment)) != tmp || filepath.Base(attachment) != attachmentName {
		t.Errorf("the attachment was %q, not a file of this run's own directory in %q", attachment, tmp)
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("the temporary directory was not removed: %v", entries)
	}
	if !strings.Contains(progress.String(), `the messages of this run have the subject "`+subject+`"`) || !strings.Contains(progress.String(), "leak lint is clean") {
		t.Errorf("progress: %q", progress.String())
	}

	set := filepath.Join(out, fixtures.FixturesDir)
	files := readFiles(t, out)
	for _, o := range []string{draft0, sent3, replyDr1, replyDr2, thread, subject, "0123456789ab", person, "dana.synthetic", m2, tmp, attachmentName, "test-profile", secretBody} {
		if strings.Contains(files, o) {
			t.Errorf("an original value reached the output: %q", o)
		}
	}
	if findings, err := fixtures.LintSet(set); err != nil || len(findings) != 0 {
		t.Errorf("the output fails the leak lint: %v %v", findings, err)
	}
	loaded, err := fixtures.Load(set)
	if err != nil || len(loaded.Entries()) != 9 {
		t.Fatalf("the output holds %d entries, %v", len(loaded.Entries()), err)
	}
	for _, e := range loaded.Entries() {
		if slices.ContainsFunc(e, func(a string) bool { return strings.HasPrefix(a, "--attach") }) {
			t.Errorf("the path of a local file is in a recorded argument list: %q", e)
		}
	}
	// The thread survives the scrubber: the reads show one conversation, as one
	// placeholder, which is not the placeholder of any of the messages. There are
	// three: the message sent, the reply draft that stayed a draft, and the reply
	// that was sent (a later run of an argument list replaces the earlier one, so
	// its read before the send is not kept; the check of it was made in memory).
	var conversations, messageIDs []string
	for _, e := range loaded.Entries() {
		if !slices.Contains(e, "get") {
			continue
		}
		res, _ := loaded.Lookup(e)
		var m struct {
			ID             string `json:"id"`
			ConversationID string `json:"conversation_id"`
		}
		if err := json.Unmarshal(res.Stdout, &m); err != nil {
			t.Fatal(err)
		}
		conversations, messageIDs = append(conversations, m.ConversationID), append(messageIDs, m.ID)
	}
	if len(conversations) != 3 {
		t.Fatalf("%d reads were recorded: %q", len(conversations), conversations)
	}
	for _, c := range conversations {
		if c == "" || c != conversations[0] || slices.Contains(messageIDs, c) {
			t.Errorf("the conversations of the reads were %q (messages %q)", conversations, messageIDs)
		}
	}
}

// Every step that fails ends the run, keeps nothing and leaves nothing after it
// unrun. A send or a send of a draft that failed says the message may have gone.
func TestStageThreeThatFailsAtAnyStepKeepsNothingAndRunsNothingAfterIt(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for step := range stageThreeRuns(t, b, "x") {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageThreeRuns(t, b, tmp)
		runs[step].Stdout, runs[step].Stderr, runs[step].Exit = "", "Error: the backend said no\n", 5
		f := fakebackend.New(t, runs...)
		err := Run(context.Background(), stageThreeConfig(f, tmp, out, nil))
		if err == nil || !strings.Contains(err.Error(), "nothing was kept") {
			t.Errorf("step %d: %v", step, err)
			continue
		}
		if sends := step == 2 || step == 8; sends != strings.Contains(err.Error(), "may have been sent") {
			t.Errorf("step %d: %v", step, err)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("step %d: something was written: %v", step, statErr)
		}
		if n := len(f.Calls(t)); n != step+1 {
			t.Errorf("step %d: %d runs, the failing one must be the last", step, n)
		}
		if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
			t.Errorf("step %d: the temporary directory was not removed: %v", step, entries)
		}
	}
}

// A result that is not the one of that very command stops the run: a reply that
// printed "sent" was not saved as a draft, and a draft whose send printed another
// id is not known to have been sent.
func TestStageThreeRefusesAnAnswerThatIsNotTheResultOfTheCommand(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for name, c := range map[string]struct {
		step   int
		answer string
		want   string
		calls  int
	}{
		"a draft that printed sent":       {1, result("sent", draft0), "nothing was kept", 2},
		"a reply draft that printed sent": {3, result("sent", replyDr1), "nothing was kept", 4},
		"a draft send of another id":      {8, result("sent", replyDr2), "may have been sent", 9},
		"a draft send that was a dry run": {8, strings.Replace(result("sent", replyDr1), `"dry_run":false`, `"dry_run":true`, 1), "may have been sent", 9},
	} {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageThreeRuns(t, b, tmp)
		runs[c.step].Stdout = c.answer
		f := fakebackend.New(t, runs...)
		err := Run(context.Background(), stageThreeConfig(f, tmp, out, nil))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("%s: something was written", name)
		}
		if n := len(f.Calls(t)); n != c.calls {
			t.Errorf("%s: %d runs, want %d", name, n, c.calls)
		}
	}
}

// The reply draft must be in the conversation of the message it answers before it
// is sent; if it is not, nothing more is sent and nothing is kept.
func TestStageThreeStopsBeforeSendingTheDraftThatIsNotInTheThread(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	get := func(id string) []string { a, _ := b.Get(id); return a }
	for name, c := range map[string]struct {
		id     string
		answer string
		want   string
	}{
		"the first reply draft in another conversation":  {replyDr1, threadMessage(replyDr1, thread2), "not in the conversation"},
		"the second reply draft in another conversation": {replyDr2, threadMessage(replyDr2, thread2), "not in the conversation"},
		"the sent message with no conversation":          {sent3, strings.Replace(threadMessage(sent3, thread), `"conversation_id":"`+thread+`",`, ``, 1), "no conversation_id"},
		"the sent message with an empty conversation":    {sent3, threadMessage(sent3, ""), "no conversation_id"},
		"a reply draft with no conversation":             {replyDr2, threadMessage(replyDr2, ""), "no conversation_id"},
	} {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageThreeRuns(t, b, tmp)
		for i := range runs {
			if slices.Equal(runs[i].Argv, get(c.id)) {
				runs[i].Stdout = c.answer
			}
		}
		f := fakebackend.New(t, runs...)
		err := Run(context.Background(), stageThreeConfig(f, tmp, out, nil))
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "nothing was kept") {
			t.Errorf("%s: %v", name, err)
		}
		for _, call := range f.Calls(t) {
			if strings.Join(commandWords(call.Argv), " ") == "mail drafts send" {
				t.Errorf("%s: the draft was sent: %q", name, call.Argv)
			}
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("%s: something was written", name)
		}
	}
}

// After "drafts send" the message must still be in the thread. The fake answers an
// argument list always the same way, so the backend here is a script that gives the
// third read of the reply draft's id (the one after the send) to a second fake.
func TestStageThreeFailsWhenTheSentReplyIsNotInTheThreadAnyMore(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the backend here is a /bin/sh script, which Windows cannot run")
	}
	b := protoncmd.Builder{Profile: "test-profile"}
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	runs := stageThreeRuns(t, b, tmp)
	first := fakebackend.New(t, runs...)
	other := slices.Clone(runs)
	get, _ := b.Get(replyDr1)
	for i := range other {
		if slices.Equal(other[i].Argv, get) {
			other[i].Stdout = threadMessage(replyDr1, thread2)
		}
	}
	second := fakebackend.New(t, other...)
	dir := t.TempDir()
	script := filepath.Join(dir, "proton")
	body := "#!/bin/sh\n" +
		"case \"$*\" in *'get'*'-- " + replyDr1 + "') n=$(cat '" + dir + "/n' 2>/dev/null || echo 0); n=$((n+1)); echo $n > '" + dir + "/n'; " +
		"if [ \"$n\" -ge 2 ]; then exec '" + second.Exe + "' \"$@\"; fi;; esac\n" +
		"exec '" + first.Exe + "' \"$@\"\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := stageThreeConfig(first, tmp, out, nil)
	cfg.Backend = script
	err := Run(context.Background(), cfg)
	if err == nil || !strings.Contains(err.Error(), "the reply that was sent as a draft is not in the conversation") || !strings.Contains(err.Error(), "nothing was kept") {
		t.Errorf("a sent reply that left its thread went unnoticed: %v", err)
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Errorf("something was written")
	}
	if n := len(first.Calls(t)); n != 9 { // up to and including the send; the last read went to the second fake
		t.Errorf("%d runs of the first fake", n)
	}
}

func TestStageThreeStopsBeforeItMakesAnythingWithoutAnAddressToSendFrom(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for name, answer := range map[string]string{
		"no address":                  `{"addresses":[],"count":0,"total":0}`,
		"an address that cannot send": strings.Replace(addressList, `"send":1`, `"send":0`, 1),
		"not the address list":        `[]`,
	} {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageThreeRuns(t, b, tmp)
		runs[0].Stdout = answer
		f := fakebackend.New(t, runs...)
		err := Run(context.Background(), stageThreeConfig(f, tmp, out, nil))
		if err == nil || !strings.Contains(err.Error(), "nothing was sent") {
			t.Errorf("%s: %v", name, err)
		}
		if n := len(f.Calls(t)); n != 1 {
			t.Errorf("%s: %d runs, want 1", name, n)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("%s: something was written", name)
		}
	}
}

func TestStageThreeWantsASignedInProfileAndKnowsItsFlags(t *testing.T) {
	for name, cfg := range map[string]Config{
		"offline":     {Backend: "x", Out: "x", Offline: true, Stage3: true},
		"stage 2":     {Backend: "x", Out: "x", Profile: "p", Stage2: true, Stage3: true},
		"a label":     {Backend: "x", Out: "x", Profile: "p", Label: "L", Stage3: true},
		"nobody":      {Backend: "x", Out: "x", Stage3: true},
		"all of them": {Backend: "x", Out: "x", Profile: "p", Stage3: true, Stage2: true, Label: "L", Offline: true},
	} {
		if err := Run(context.Background(), cfg); err == nil {
			t.Errorf("%s: a stage-3 recording was accepted", name)
		}
	}
	for name, args := range map[string][]string{
		"stage 3 and stage 2":       {"--stage3", "--stage2", "p"},
		"stage 3 and offline":       {"--stage3", "--offline"},
		"stage 3 and a label":       {"--stage3", "--label", "L", "p"},
		"stage 3 without a profile": {"--stage3"},
		"stage 3 with two profiles": {"--stage3", "p", "q"},
	} {
		code, out, errOut := cli(t, nil, args...)
		if code != 2 || out != "" || !strings.Contains(errOut, "usage: fixturerecord") || !strings.Contains(errOut, "--stage3") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, out, errOut)
		}
	}
}
