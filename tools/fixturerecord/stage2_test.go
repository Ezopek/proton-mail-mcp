package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/fixtures"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
)

// Synthetic: made-up identifiers, an invented person, an invented label.
const (
	labelID, labelName = "c3ludGgtbGFiZWwtMDAwMS1hYmNkZWZnaGlq", "Synthetic Private Label"
	nonceBytes         = "\x01\x23\x45\x67\x89\xab"
	subject            = "fixturerecord 0123456789ab"
)

// The ids of the three messages of a run: full message ids (88 characters).
var sent1, reply1, reply2 = offlineID("c3ludGgtc2VudC0wMDAxLWFiY2RlZmdoaWpr"), offlineID("c3ludGgtcmVwbHktMDAwMS1hYmNkZWZnaGlq"), offlineID("c3ludGgtcmVwbHktMDAwMi1hYmNkZWZnaGlq")

const addressList = `{"addresses":[{"id":"` + m2 + `","email":"` + person + `","display_name":"Dana Synthetic","type":1,"status":1,"order":1,"send":1,"receive":1,"has_keys":true,"end_to_end":true}],"count":1,"total":1}`
const labelList = `{"labels":[{"id":"` + labelID + `","name":"` + labelName + `","color":"#ff0000","type":1}],"count":1,"total":1}`

func result(action string, ids ...string) string {
	b, _ := json.Marshal(map[string]any{"action": action, "count": len(ids), "dry_run": false, "ids": ids, "kind": "message", "name": subject})
	return string(b)
}

// stageTwoRuns is what the fake answers to a stage-2 recording, in the order the
// recorder runs it.
func stageTwoRuns(t *testing.T, b protoncmd.Builder, tmp string) []fakebackend.Run {
	t.Helper()
	attach := filepath.Join(tmp, "any")
	send, _ := b.Send(protoncmd.SendSpec{To: []string{person}, Subject: subject, Body: sentBody, Attach: []string{attach}})
	reply1Cmd, _ := b.Reply(sent1, protoncmd.ReplySpec{Body: replyBody, Attach: []string{attach}})
	reply2Cmd, _ := b.Reply(sent1, protoncmd.ReplySpec{Body: replyBody, Attach: []string{attach}, Everyone: true})
	move, _ := b.Move("archive", sent1)
	label, _ := b.Label(labelID, sent1, reply1)
	unlabel, _ := b.Unlabel(labelID, sent1, reply1)
	read, _ := b.MarkRead(sent1)
	unread, _ := b.MarkUnread(sent1)
	trash, _ := b.Trash(sent1, reply1, reply2)
	return []fakebackend.Run{
		{Argv: b.Addresses(), Stdout: addressList},
		{Argv: b.Labels(), Stdout: labelList},
		{Argv: send.Argv, Stdout: result("sent", sent1)},
		{Argv: reply1Cmd.Argv, Stdout: result("sent", reply1)},
		{Argv: reply2Cmd.Argv, Stdout: result("sent", reply2)},
		{Argv: move, Stdout: result("moved", sent1)},
		{Argv: label, Stdout: result("labelled", sent1, reply1)},
		{Argv: unlabel, Stdout: result("unlabelled", sent1, reply1)},
		{Argv: read, Stdout: result("marked_read", sent1)},
		{Argv: unread, Stdout: result("marked_unread", sent1)},
		{Argv: trash, Stdout: result("trashed", sent1, reply1, reply2)},
	}
}

func stageTwoConfig(f *fakebackend.Fake, tmp, out string, progress *bytes.Buffer) Config {
	cfg := Config{Backend: f.Exe, Profile: "test-profile", Stage2: true, Out: out, TempDir: tmp, Rand: strings.NewReader(nonceBytes)}
	if progress != nil {
		cfg.Progress = progress
	}
	return cfg
}

func TestStageTwoSendsRepliesAndChangesOnlyWhatItMadeThroughTheCommandMap(t *testing.T) {
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	b := protoncmd.Builder{Profile: "test-profile"}
	f := fakebackend.New(t, stageTwoRuns(t, b, tmp)...)
	var progress bytes.Buffer
	if err := Run(context.Background(), stageTwoConfig(f, tmp, out, &progress)); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	var words []string
	created := []string{sent1, reply1, reply2}
	var attachment string
	for _, c := range calls {
		stageOne(t, c.Argv, true)
		w := strings.Join(commandWords(c.Argv), " ")
		words = append(words, w)
		if !slices.Contains(c.Argv, "--profile=test-profile") {
			t.Errorf("the profile was not passed: %q", c.Argv)
		}
		// Whatever changes messages names only messages this run created.
		if i := slices.Index(c.Argv, "--"); i >= 0 {
			ids := c.Argv[i+1:]
			if w == "mail messages reply" {
				if !slices.Equal(ids, []string{sent1}) {
					t.Errorf("a reply to %q, not to the message this run sent", ids)
				}
				continue
			}
			for _, id := range ids {
				if !slices.Contains(created, id) {
					t.Errorf("%s acts on %q, which this run did not create", w, id)
				}
			}
		}
		for _, a := range c.Argv {
			if v, ok := strings.CutPrefix(a, "--attach="); ok {
				attachment = v
			}
		}
		switch w {
		case "mail messages send":
			if c.Stdin != sentBody || !slices.Contains(c.Argv, "--to="+person) || !slices.Contains(c.Argv, "--subject="+subject) || !slices.Contains(c.Argv, "--body=-") {
				t.Errorf("send: %q, stdin %q", c.Argv, c.Stdin)
			}
		case "mail messages reply":
			if c.Stdin != replyBody || !slices.Contains(c.Argv, "--body=-") {
				t.Errorf("reply: %q, stdin %q", c.Argv, c.Stdin)
			}
		default:
			if c.Stdin != "" {
				t.Errorf("%s was given standard input", w)
			}
		}
		for _, a := range c.Argv {
			if strings.Contains(a, sentBody) || strings.Contains(a, replyBody) {
				t.Errorf("a body is in argv: %q", c.Argv)
			}
		}
	}
	want := []string{"mail settings addresses list", "mail settings labels list", "mail messages send", "mail messages reply", "mail messages reply",
		"mail messages move", "mail messages label", "mail messages unlabel", "mail messages mark read", "mail messages mark unread", "mail messages trash"}
	if !slices.Equal(words, want) {
		t.Errorf("runs:\n got %q\nwant %q", words, want)
	}
	if !slices.Contains(calls[4].Argv, "--everyone=true") || slices.Contains(calls[3].Argv, "--everyone=true") {
		t.Errorf("the second reply is the reply-all, the first is not: %q %q", calls[3].Argv, calls[4].Argv)
	}
	if !slices.Contains(calls[5].Argv, "--into=archive") || !slices.Contains(calls[6].Argv, "--label="+labelID) || !slices.Contains(calls[7].Argv, "--label="+labelID) {
		t.Errorf("the move or label targets: %q %q %q", calls[5].Argv, calls[6].Argv, calls[7].Argv)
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
	for _, o := range []string{sent1, reply1, reply2, labelID, labelName, subject, "0123456789ab", person, "dana.synthetic", m2, tmp, attachmentName, "test-profile"} {
		if strings.Contains(files, o) {
			t.Errorf("an original value reached the output: %q", o)
		}
	}
	if findings, err := fixtures.LintSet(set); err != nil || len(findings) != 0 {
		t.Errorf("the output fails the leak lint: %v %v", findings, err)
	}
	loaded, err := fixtures.Load(set)
	if err != nil || len(loaded.Entries()) != 11 {
		t.Fatalf("the output holds %d entries, %v", len(loaded.Entries()), err)
	}
	labelled := 0
	for _, e := range loaded.Entries() {
		// A label is named by its id, as the server passes it: the recorded
		// argument is the placeholder of the id, the one the labels list has.
		if slices.Contains(e, "label") || slices.Contains(e, "unlabel") {
			labelled++
			if !slices.ContainsFunc(e, func(a string) bool { return strings.HasPrefix(a, "--label=id-") }) {
				t.Errorf("a label is not named by its id in %q", e)
			}
		}
		if slices.ContainsFunc(e, func(a string) bool { return strings.HasPrefix(a, "--attach") }) {
			t.Errorf("the path of a local file is in a recorded argument list: %q", e)
		}
	}
	if labelled != 2 {
		t.Errorf("%d recorded runs name a label, want 2", labelled)
	}
}

func TestStageTwoThatFailsAtAnyStepKeepsNothingAndRunsNothingAfterIt(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for step := range stageTwoRuns(t, b, "x") {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageTwoRuns(t, b, tmp)
		runs[step].Stdout, runs[step].Stderr, runs[step].Exit = "", "Error: the backend said no\n", 5
		f := fakebackend.New(t, runs...)
		err := Run(context.Background(), stageTwoConfig(f, tmp, out, nil))
		if err == nil || !strings.Contains(err.Error(), "nothing was kept") {
			t.Errorf("step %d: %v", step, err)
			continue
		}
		if step >= 2 && step <= 4 && !strings.Contains(err.Error(), "may have been sent") {
			t.Errorf("step %d, a send that failed: %v", step, err)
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

func TestStageTwoStopsBeforeItSendsAnythingWithoutAnAddressOrALabel(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for name, c := range map[string]struct {
		step   int
		answer string
		label  string
		calls  int
		want   string
	}{
		"no address":                  {0, `{"addresses":[],"count":0,"total":0}`, "", 1, "no address that can send"},
		"an address that cannot send": {0, strings.Replace(addressList, `"send":1`, `"send":0`, 1), "", 1, "no address that can send"},
		"a disabled address":          {0, strings.Replace(addressList, `"status":1`, `"status":0`, 1), "", 1, "no address that can send"},
		"not the address list":        {0, `[]`, "", 1, "no addresses array"},
		"no label":                    {1, `{"labels":[],"count":0,"total":0}`, "", 2, "no label to attach"},
		"not the label list":          {1, `[]`, "", 2, "no labels array"},
		"a label of another name":     {1, labelList, "Another", 2, "no label of the name given"},
	} {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageTwoRuns(t, b, tmp)
		runs[c.step].Stdout = c.answer
		f := fakebackend.New(t, runs...)
		cfg := stageTwoConfig(f, tmp, out, nil)
		cfg.Label = c.label
		err := Run(context.Background(), cfg)
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "nothing was sent") {
			t.Errorf("%s: %v", name, err)
		}
		if n := len(f.Calls(t)); n != c.calls {
			t.Errorf("%s: %d runs, want %d", name, n, c.calls)
		}
		for _, call := range f.Calls(t) {
			if strings.Contains(strings.Join(call.Argv, " "), "send") || strings.Contains(strings.Join(call.Argv, " "), "reply") {
				t.Errorf("%s: %q", name, call.Argv)
			}
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("%s: something was written", name)
		}
	}
}

func TestStageTwoUsesTheLabelItWasGivenByNameOrId(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for _, label := range []string{labelName, labelID} {
		tmp := t.TempDir()
		f := fakebackend.New(t, stageTwoRuns(t, b, tmp)...)
		cfg := stageTwoConfig(f, tmp, filepath.Join(t.TempDir(), "out"), nil)
		cfg.Label = label
		if err := Run(context.Background(), cfg); err != nil {
			t.Errorf("%q: %v", label, err)
		}
	}
}

func TestStageTwoRefusesAChangeThatReachedFewerMessagesThanItNamed(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for _, step := range []int{5, 6, 10} {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageTwoRuns(t, b, tmp)
		runs[step].Stdout = result(map[int]string{5: "moved", 6: "labelled", 10: "trashed"}[step], sent1)
		if step == 5 {
			runs[step].Stdout = result("moved", reply1) // the right count, the wrong message
		}
		err := Run(context.Background(), stageTwoConfig(fakebackend.New(t, runs...), tmp, out, nil))
		if err == nil || !strings.Contains(err.Error(), "nothing was kept") {
			t.Errorf("step %d: %v", step, err)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("step %d: something was written", step)
		}
	}
}

func TestStageTwoWantsASignedInProfileAndKnowsItsFlags(t *testing.T) {
	if err := Run(context.Background(), Config{Backend: "x", Out: "x", Offline: true, Stage2: true}); err == nil {
		t.Error("an offline stage 2 was accepted")
	}
	if err := Run(context.Background(), Config{Backend: "x", Out: "x", Profile: "p", Label: "L"}); err == nil {
		t.Error("a label without stage 2 was accepted")
	}
	for name, args := range map[string][]string{
		"a label without stage 2":   {"--label", "L", "p"},
		"stage 2 and offline":       {"--stage2", "--offline"},
		"stage 2 without a profile": {"--stage2"},
	} {
		code, out, errOut := cli(t, nil, args...)
		if code != 2 || out != "" || !strings.Contains(errOut, "usage: fixturerecord") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, out, errOut)
		}
	}
}
