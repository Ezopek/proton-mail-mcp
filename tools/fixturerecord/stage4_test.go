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

// Synthetic: the message a stage-4 run replies to (received from someone else, with
// the profile's own address as its Reply-To), and the three drafts the run makes.
var (
	parent4 = offlineID("c3ludGgtcGFyZW50LTAwMDEtYWJjZGVmZ2hpaj")
	draftA  = offlineID("c3ludGgtZHJhZnQtYS0wMDAxLWFiY2RlZmdoaQ")
	draftB  = offlineID("c3ludGgtZHJhZnQtYi0wMDAxLWFiY2RlZmdoaQ")
	draftC  = offlineID("c3ludGgtZHJhZnQtYy0wMDAxLWFiY2RlZmdoaQ")
)

const (
	external  = "sender.synthetic@elsewhere.synthetic.test"
	otherOwn  = "second.synthetic@mail.synthetic.test"
	otherAddr = "c3ludGgtYWRkci0wMDAyLWFiY2RlZmdoaWprbG1ubw=="
)

// fourMessage is a message read in full: from, to (and cc and bcc) as given, on the
// address m2 (the one of addressList).
func fourMessage(id, from string, to, cc, bcc []string, addressID string) string {
	list := func(a []string) []any {
		out := []any{}
		for _, x := range a {
			out = append(out, map[string]string{"Name": x, "Address": x})
		}
		return out
	}
	b, _ := json.Marshal(map[string]any{
		"id": id, "conversation_id": thread, "subject": subject, "from": map[string]string{"Name": from, "Address": from},
		"to": list(to), "cc": list(cc), "bcc": list(bcc), "body": secretBody, "mime_type": "text/plain", "address_id": addressID, "attachments": []any{},
	})
	return string(b)
}

// The runs of a stage-4 recording, in the order the recorder runs them.
const (
	stepAddresses = iota
	stepParent
	stepReplyA
	stepReplyB
	stepCreateC
	stepGetA
	stepGetB
	stepGetC
	stepSendA
	stepSendB
	stepSendC
	stepCount
)

func stageFourRuns(t *testing.T, b protoncmd.Builder) []fakebackend.Run {
	t.Helper()
	get := func(id string) []string { a, _ := b.Get(id); return a }
	replyA, _ := b.ReplyDraft(parent4, protoncmd.ReplySpec{Body: replyBody})
	replyB, _ := b.ReplyDraft(parent4, protoncmd.ReplySpec{From: m2, Body: replyBody})
	create, _ := b.DraftCreate(protoncmd.SendSpec{To: []string{person}, Subject: subject + " draft", Body: draftBody})
	sendA, _ := b.DraftSend(draftA)
	sendB, _ := b.DraftSend(draftB)
	sendC, _ := b.DraftSend(draftC)
	own := []string{person}
	return []fakebackend.Run{
		stepAddresses: {Argv: b.Addresses(), Stdout: addressList},
		stepParent:    {Argv: get(parent4), Stdout: fourMessage(parent4, external, own, nil, nil, m2)},
		stepReplyA:    {Argv: replyA.Argv, Stdout: draftResult("saved", "Re: "+subject, draftA)},
		stepReplyB:    {Argv: replyB.Argv, Stdout: draftResult("saved", "Re: "+subject, draftB)},
		stepCreateC:   {Argv: create.Argv, Stdout: draftResult("created", subject+" draft", draftC)},
		stepGetA:      {Argv: get(draftA), Stdout: fourMessage(draftA, person, own, nil, nil, m2)},
		stepGetB:      {Argv: get(draftB), Stdout: fourMessage(draftB, person, own, nil, nil, m2)},
		stepGetC:      {Argv: get(draftC), Stdout: fourMessage(draftC, person, own, nil, nil, m2)},
		stepSendA:     {Argv: sendA, Stdout: result("sent", draftA)},
		stepSendB:     {Argv: sendB, Stdout: result("sent", draftB)},
		stepSendC:     {Argv: sendC, Stdout: result("sent", draftC)},
	}
}

func stageFourConfig(f *fakebackend.Fake, tmp, out string, progress *bytes.Buffer) Config {
	cfg := Config{Backend: f.Exe, Profile: "test-profile", Stage4: true, Parent: parent4, Out: out, TempDir: tmp, Rand: strings.NewReader(nonceBytes)}
	if progress != nil {
		cfg.Progress = progress
	}
	return cfg
}

func TestStageFourMakesAllDraftsReadsThemAndOnlyThenSends(t *testing.T) {
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	b := protoncmd.Builder{Profile: "test-profile"}
	f := fakebackend.New(t, stageFourRuns(t, b)...)
	var progress bytes.Buffer
	if err := Run(context.Background(), stageFourConfig(f, tmp, out, &progress)); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	var words []string
	for _, c := range calls {
		stageOne(t, c.Argv, true)
		words = append(words, strings.Join(commandWords(c.Argv), " "))
		if !slices.Contains(c.Argv, "--profile=test-profile") {
			t.Errorf("the profile was not passed: %q", c.Argv)
		}
		// Nothing is acted on by id but the message that was named and the drafts the
		// run made.
		if i := slices.Index(c.Argv, "--"); i >= 0 {
			for _, id := range c.Argv[i+1:] {
				if !slices.Contains([]string{parent4, draftA, draftB, draftC}, id) {
					t.Errorf("%s acts on %q, which this run did not make and was not given", words[len(words)-1], id)
				}
			}
		}
		for _, a := range c.Argv {
			if strings.Contains(a, replyBody) || strings.Contains(a, draftBody) {
				t.Errorf("a body is in argv: %q", c.Argv)
			}
		}
		wantStdin := map[string]string{"mail drafts create": draftBody, "mail messages reply": replyBody}[words[len(words)-1]]
		if c.Stdin != wantStdin {
			t.Errorf("%s: stdin %q, want %q", words[len(words)-1], c.Stdin, wantStdin)
		}
	}
	want := []string{"mail settings addresses list", "mail messages get", "mail messages reply", "mail messages reply", "mail drafts create",
		"mail messages get", "mail messages get", "mail messages get", "mail drafts send", "mail drafts send", "mail drafts send"}
	if !slices.Equal(words, want) {
		t.Fatalf("runs:\n got %q\nwant %q", words, want)
	}
	last := func(i int) string { return calls[i].Argv[len(calls[i].Argv)-1] }
	// Both replies are drafts and plain text; the second is from the address id of the
	// parent as that message says it, and the first has no sender at all.
	for i, c := range calls[stepReplyA : stepReplyB+1] {
		if !slices.Contains(c.Argv, "--draft=true") || !slices.Contains(c.Argv, "--html=false") || last(stepReplyA+i) != parent4 {
			t.Errorf("reply draft %d: %q", i, c.Argv)
		}
		hasFrom := slices.ContainsFunc(c.Argv, func(a string) bool { return strings.HasPrefix(a, "--from") })
		if hasFrom != (i == 1) || (i == 1 && !slices.Contains(c.Argv, "--from="+m2)) {
			t.Errorf("reply draft %d: --from is %v: %q", i, hasFrom, c.Argv)
		}
	}
	// Every draft was made, and all three read (the plain one too), before the first of
	// them was sent, and each was sent by the id its own run printed.
	for i, id := range []string{parent4, draftA, draftB, draftC} {
		if got := last([]int{stepParent, stepGetA, stepGetB, stepGetC}[i]); got != id {
			t.Errorf("read %d is of %q, want %q", i, got, id)
		}
	}
	for i, id := range []string{draftA, draftB, draftC} {
		if got := last(stepSendA + i); got != id {
			t.Errorf("send %d is of %q, want %q", i, got, id)
		}
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("the temporary directory holds %v", entries)
	}
	if !strings.Contains(progress.String(), `the messages of this run have the subject "`+subject+`"`) || !strings.Contains(progress.String(), "leak lint is clean") {
		t.Errorf("progress: %q", progress.String())
	}

	set := filepath.Join(out, fixtures.FixturesDir)
	files := readFiles(t, out)
	for _, o := range []string{parent4, draftA, draftB, draftC, thread, subject, "0123456789ab", person, external, "dana.synthetic", "sender.synthetic", secretBody, tmp, "test-profile"} {
		if strings.Contains(files, o) {
			t.Errorf("an original value reached the output: %q", o)
		}
	}
	if findings, err := fixtures.LintSet(set); err != nil || len(findings) != 0 {
		t.Errorf("the output fails the leak lint: %v %v", findings, err)
	}
	loaded, err := fixtures.Load(set)
	if err != nil || len(loaded.Entries()) != stepCount {
		t.Fatalf("the output holds %d entries, %v", len(loaded.Entries()), err)
	}
	// The reply drafts show where they go: to a recipient that is not the sender of the
	// parent, as two different placeholders. The reads are the ones made before the
	// send, since no read follows it.
	// The ids are placeholders in the output, so the reads are found by their order.
	var reads []struct {
		From struct{ Address string }
		To   []struct{ Address string }
	}
	for _, e := range loaded.Entries() {
		if !slices.Contains(e, "get") {
			continue
		}
		res, _ := loaded.Lookup(e)
		var m struct {
			From struct{ Address string }
			To   []struct{ Address string }
		}
		if err := json.Unmarshal(res.Stdout, &m); err != nil {
			t.Fatal(err)
		}
		reads = append(reads, m)
	}
	if len(reads) != 4 {
		t.Fatalf("%d reads were recorded", len(reads))
	}
	// The parent is the one read whose sender is not its recipient (it came from the
	// outside); the three drafts are from the profile to the profile. The recipient of
	// each draft is a placeholder other than the sender of the parent.
	var parentFrom string
	var draftTo []string
	for _, m := range reads {
		if len(m.To) != 1 {
			t.Fatalf("a read with %d recipients", len(m.To))
		}
		if m.From.Address != m.To[0].Address {
			if parentFrom != "" {
				t.Fatalf("two reads of a message from the outside")
			}
			parentFrom = m.From.Address
			continue
		}
		draftTo = append(draftTo, m.To[0].Address)
	}
	if parentFrom == "" || len(draftTo) != 3 {
		t.Fatalf("the reads: parent from %q, %d drafts", parentFrom, len(draftTo))
	}
	for _, to := range draftTo {
		if to == parentFrom || to == "" {
			t.Errorf("a reply draft to %q, the sender of the parent is %q", to, parentFrom)
		}
	}
}

// Every gate that stops the run does so after the drafts were made and before the
// first "drafts send", with nothing kept.
func TestStageFourStopsBeforeSendingWhatTheDraftsDoNotShow(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	get := func(id string) []string { a, _ := b.Get(id); return a }
	own := []string{person}
	for name, c := range map[string]struct {
		argv   []string
		answer string
		want   string
		calls  int // runs started, the failing one last
	}{
		"a parent from the profile's own address": {get(parent4), fourMessage(parent4, person, own, nil, nil, m2), "from one of the profile's own addresses", 2},
		"a parent with no address id":             {get(parent4), fourMessage(parent4, external, own, nil, nil, ""), "carries no address id", 2},
		"a parent with another address id":        {get(parent4), fourMessage(parent4, external, own, nil, nil, otherAddr), "carries no address id", 2},
		"a parent that is another message":        {get(parent4), fourMessage(draftA, external, own, nil, nil, m2), "is not that message", 2},
		"a reply without a Reply-To (to the sender)": {get(draftA), fourMessage(draftA, person, []string{external}, nil, nil, m2),
			"not one of the profile's own", 6},
		"a reply from an address id to the sender": {get(draftB), fourMessage(draftB, person, []string{external}, nil, nil, m2), "not one of the profile's own", 7},
		"a reply with a cc outside":                {get(draftA), fourMessage(draftA, person, own, []string{external}, nil, m2), "not one of the profile's own", 6},
		"a reply with a bcc outside":               {get(draftB), fourMessage(draftB, person, own, nil, []string{external}, m2), "not one of the profile's own", 7},
		"a reply with no recipient":                {get(draftA), fourMessage(draftA, person, nil, nil, nil, m2), "no recipient", 6},
		"a reply to the profile and to an address it does not have": {get(draftA), fourMessage(draftA, person, []string{otherOwn, person}, nil, nil, m2),
			"not one of the profile's own", 6},
		"a reply from another address":      {get(draftA), fourMessage(draftA, otherOwn, own, nil, nil, m2), "not from the address the message it answers arrived on", 6},
		"a reply from the sender's address": {get(draftB), fourMessage(draftB, external, own, nil, nil, m2), "not from the address the message it answers arrived on", 7},
		"a plain draft to someone outside":  {get(draftC), fourMessage(draftC, person, []string{external}, nil, nil, m2), "not one of the profile's own", 8},
		"a plain draft with a bcc outside":  {get(draftC), fourMessage(draftC, person, own, nil, []string{external}, m2), "not one of the profile's own", 8},
		"a read of another message":         {get(draftB), fourMessage(draftA, person, own, nil, nil, m2), "is not that message", 7},
		"a read with no sender":             {get(draftA), strings.Replace(fourMessage(draftA, person, own, nil, nil, m2), `"from":{"Address":"`+person+`","Name":"`+person+`"},`, ``, 1), "is not that message", 6},
	} {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageFourRuns(t, b)
		i := slices.IndexFunc(runs, func(r fakebackend.Run) bool { return slices.Equal(r.Argv, c.argv) })
		runs[i].Stdout = c.answer
		f := fakebackend.New(t, runs...)
		err := Run(context.Background(), stageFourConfig(f, tmp, out, nil))
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "nothing was sent") {
			t.Errorf("%s: %v", name, err)
		}
		calls := f.Calls(t)
		if len(calls) != c.calls {
			t.Errorf("%s: %d runs, want %d", name, len(calls), c.calls)
		}
		for _, call := range calls {
			if strings.Join(commandWords(call.Argv), " ") == "mail drafts send" {
				t.Errorf("%s: a draft was sent: %q", name, call.Argv)
			}
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("%s: something was written", name)
		}
		if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
			t.Errorf("%s: the temporary directory holds %v", name, entries)
		}
	}
}

// An address list the run cannot use stops it before it reads or makes anything.
func TestStageFourStopsBeforeItMakesAnythingWithoutAnAddressToWorkWith(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for name, answer := range map[string]string{
		"no address":                  `{"addresses":[],"count":0,"total":0}`,
		"a disabled address":          strings.Replace(addressList, `"status":1`, `"status":0`, 1),
		"not the address list":        `[]`,
		"an address that cannot send": strings.Replace(addressList, `"send":1`, `"send":0`, 1),
	} {
		runs := stageFourRuns(t, b)
		runs[stepAddresses].Stdout = answer
		f := fakebackend.New(t, runs...)
		err := Run(context.Background(), stageFourConfig(f, t.TempDir(), filepath.Join(t.TempDir(), "out"), nil))
		if err == nil || !strings.Contains(err.Error(), "nothing was sent") {
			t.Errorf("%s: %v", name, err)
		}
		// The first four stop at the list; one that cannot send is found on the parent, one read later.
		if n := len(f.Calls(t)); n != 1 && !(name == "an address that cannot send" && n == 2) {
			t.Errorf("%s: %d runs", name, n)
		}
	}
}

// Every step that fails ends the run, keeps nothing and leaves nothing after it
// unrun. A send of a draft that failed says the message may have been sent, and
// names the draft.
func TestStageFourThatFailsAtAnyStepKeepsNothingAndRunsNothingAfterIt(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for step := range stepCount {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageFourRuns(t, b)
		runs[step].Stdout, runs[step].Stderr, runs[step].Exit = "", "Error: the backend said no\n", 5
		f := fakebackend.New(t, runs...)
		err := Run(context.Background(), stageFourConfig(f, tmp, out, nil))
		if err == nil || !strings.Contains(err.Error(), "nothing was kept") {
			t.Errorf("step %d: %v", step, err)
			continue
		}
		if sends := step >= stepSendA; sends != strings.Contains(err.Error(), "may have been sent") {
			t.Errorf("step %d: %v", step, err)
		}
		if step >= stepSendA && !strings.Contains(err.Error(), "the draft "+[]string{draftA, draftB, draftC}[step-stepSendA]) {
			t.Errorf("step %d: the error does not name the draft: %v", step, err)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("step %d: something was written: %v", step, statErr)
		}
		if n := len(f.Calls(t)); n != step+1 {
			t.Errorf("step %d: %d runs, the failing one must be the last", step, n)
		}
	}
}

func TestStageFourRefusesAnAnswerThatIsNotTheResultOfTheCommand(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for name, c := range map[string]struct {
		step   int
		answer string
		want   string
		calls  int
	}{
		"a reply draft that printed sent": {stepReplyA, result("sent", draftA), "nothing was kept", 3},
		"a draft that printed sent":       {stepCreateC, result("sent", draftC), "nothing was kept", 5},
		"a draft send of another id":      {stepSendA, result("sent", draftB), "may have been sent", 9},
		"a draft send that was a dry run": {stepSendB, strings.Replace(result("sent", draftB), `"dry_run":false`, `"dry_run":true`, 1), "may have been sent", 10},
		"a reply draft saved with two ids": {stepReplyB, `{"action":"saved","count":2,"dry_run":false,"ids":["` + draftA + `","` + draftB + `"],"kind":"draft"}`,
			"nothing was kept", 4},
		"a draft send that printed nothing": {stepSendC, ``, "may have been sent", 11},
	} {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageFourRuns(t, b)
		runs[c.step].Stdout = c.answer
		f := fakebackend.New(t, runs...)
		err := Run(context.Background(), stageFourConfig(f, tmp, out, nil))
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

func TestStageFourNeedsAProfileAndAParentAndKnowsItsFlags(t *testing.T) {
	for name, cfg := range map[string]Config{
		"no parent":                      {Backend: "x", Out: "x", Profile: "p", Stage4: true},
		"a parent but not a stage-4 run": {Backend: "x", Out: "x", Profile: "p", Parent: parent4},
		"offline":                        {Backend: "x", Out: "x", Offline: true, Stage4: true, Parent: parent4},
		"stage 2":                        {Backend: "x", Out: "x", Profile: "p", Stage2: true, Stage4: true, Parent: parent4},
		"stage 3":                        {Backend: "x", Out: "x", Profile: "p", Stage3: true, Stage4: true, Parent: parent4},
		"a label":                        {Backend: "x", Out: "x", Profile: "p", Label: "L", Stage4: true, Parent: parent4},
		"nobody":                         {Backend: "x", Out: "x", Stage4: true, Parent: parent4},
	} {
		if err := Run(context.Background(), cfg); err == nil {
			t.Errorf("%s: a stage-4 recording was accepted", name)
		}
	}
	for name, args := range map[string][]string{
		"stage 4 without a parent":  {"--stage4", "p"},
		"a parent without stage 4":  {"--parent", parent4, "p"},
		"stage 4 and stage 2":       {"--stage4", "--parent", parent4, "--stage2", "p"},
		"stage 4 and stage 3":       {"--stage4", "--parent", parent4, "--stage3", "p"},
		"stage 4 and offline":       {"--stage4", "--parent", parent4, "--offline"},
		"stage 4 and a label":       {"--stage4", "--parent", parent4, "--label", "L", "p"},
		"stage 4 without a profile": {"--stage4", "--parent", parent4},
		"stage 4 with two profiles": {"--stage4", "--parent", parent4, "p", "q"},
	} {
		code, out, errOut := cli(t, nil, args...)
		if code != 2 || out != "" || !strings.Contains(errOut, "usage: fixturerecord") || !strings.Contains(errOut, "--stage4") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, out, errOut)
		}
	}
}

// A parent that is not a full id (the backend would take it for text to search for)
// is refused before any run of the backend.
func TestStageFourRefusesAParentThatIsNotAFullIDBeforeRunningAnything(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for _, parent := range []string{"a subject to search for", "short", "-x"} {
		f := fakebackend.New(t, stageFourRuns(t, b)...)
		cfg := stageFourConfig(f, t.TempDir(), filepath.Join(t.TempDir(), "out"), nil)
		cfg.Parent = parent
		if err := Run(context.Background(), cfg); err == nil || len(f.Calls(t)) != 0 {
			t.Errorf("%q: %v, %d runs", parent, err, len(f.Calls(t)))
		}
	}
}

// Synthetic: a second parent that arrived on a +tag form of the profile's address, and
// the fourth draft, the reply to it from the address id.
var (
	plusParent4 = offlineID("c3ludGgtcGx1cy0wMDAxLWFiY2RlZmdoaWprbG0")
	draftD      = offlineID("c3ludGgtZHJhZnQtZC0wMDAxLWFiY2RlZmdoaQ")
)

const plusForm = "dana.synthetic+tag@mail.synthetic.test"

// The runs of a stage-4 recording with a plus-alias parent, in the order the recorder
// runs them (the four sends come last).
const (
	plusAddresses = iota
	plusParentRead
	plusPlusRead
	plusReplyA
	plusReplyB
	plusCreateC
	plusReplyD
	plusGetA
	plusGetB
	plusGetC
	plusGetD
	plusSendA
	plusSendB
	plusSendC
	plusSendD
	plusCount
)

func stageFourPlusRuns(t *testing.T, b protoncmd.Builder) []fakebackend.Run {
	t.Helper()
	base := stageFourRuns(t, b)
	get := func(id string) []string { a, _ := b.Get(id); return a }
	replyD, _ := b.ReplyDraft(plusParent4, protoncmd.ReplySpec{From: m2, Body: replyBody})
	sendD, _ := b.DraftSend(draftD)
	own := []string{person}
	return []fakebackend.Run{
		plusAddresses:  base[stepAddresses],
		plusParentRead: base[stepParent],
		plusPlusRead:   {Argv: get(plusParent4), Stdout: fourMessage(plusParent4, external, []string{plusForm}, nil, nil, m2)},
		plusReplyA:     base[stepReplyA],
		plusReplyB:     base[stepReplyB],
		plusCreateC:    base[stepCreateC],
		plusReplyD:     {Argv: replyD.Argv, Stdout: draftResult("saved", "Re: "+subject, draftD)},
		plusGetA:       base[stepGetA],
		plusGetB:       base[stepGetB],
		plusGetC:       base[stepGetC],
		plusGetD:       {Argv: get(draftD), Stdout: fourMessage(draftD, person, own, nil, nil, m2)},
		plusSendA:      base[stepSendA],
		plusSendB:      base[stepSendB],
		plusSendC:      base[stepSendC],
		plusSendD:      {Argv: sendD, Stdout: result("sent", draftD)},
	}
}

func stageFourPlusConfig(f *fakebackend.Fake, tmp, out string) Config {
	cfg := stageFourConfig(f, tmp, out, nil)
	cfg.PlusParent = plusParent4
	return cfg
}

// With a plus-alias parent the run reads it and makes a fourth draft, a reply to it from
// the address id, reads that draft with the others before anything is sent, and sends
// it last. No reply to the plus-alias parent names no sender.
func TestStageFourWithAPlusAliasParentRepliesToItFromItsAddressID(t *testing.T) {
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	b := protoncmd.Builder{Profile: "test-profile"}
	f := fakebackend.New(t, stageFourPlusRuns(t, b)...)
	if err := Run(context.Background(), stageFourPlusConfig(f, tmp, out)); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	var words []string
	for _, c := range calls {
		stageOne(t, c.Argv, true)
		words = append(words, strings.Join(commandWords(c.Argv), " "))
	}
	want := []string{"mail settings addresses list", "mail messages get", "mail messages get", "mail messages reply", "mail messages reply", "mail drafts create",
		"mail messages reply", "mail messages get", "mail messages get", "mail messages get", "mail messages get", "mail drafts send", "mail drafts send", "mail drafts send", "mail drafts send"}
	if !slices.Equal(words, want) {
		t.Fatalf("runs:\n got %q\nwant %q", words, want)
	}
	reply := calls[plusReplyD].Argv
	if !slices.Contains(reply, "--from="+m2) || !slices.Contains(reply, "--draft=true") || !slices.Contains(reply, "--html=false") || reply[len(reply)-1] != plusParent4 {
		t.Errorf("the reply to the plus-alias parent: %q", reply)
	}
	for i, id := range []string{parent4, plusParent4} {
		if got := calls[[]int{plusParentRead, plusPlusRead}[i]].Argv; got[len(got)-1] != id {
			t.Errorf("read %d is of %q, want %q", i, got[len(got)-1], id)
		}
	}
	for i, id := range []string{draftA, draftB, draftC, draftD} {
		if got := calls[plusGetA+i].Argv; got[len(got)-1] != id {
			t.Errorf("read of draft %d is of %q, want %q", i, got[len(got)-1], id)
		}
		if got := calls[plusSendA+i].Argv; got[len(got)-1] != id {
			t.Errorf("send %d is of %q, want %q", i, got[len(got)-1], id)
		}
	}
	files := readFiles(t, out)
	for _, o := range []string{plusParent4, draftD, plusForm, "+tag", person, external} {
		if strings.Contains(files, o) {
			t.Errorf("an original value reached the output: %q", o)
		}
	}
	loaded, err := fixtures.Load(filepath.Join(out, fixtures.FixturesDir))
	if err != nil || len(loaded.Entries()) != plusCount {
		t.Fatalf("the output holds %d entries, %v", len(loaded.Entries()), err)
	}
	// The recording shows the property by a join the scrubber keeps: the address list
	// names the address of the account by id and email; the plus-alias parent carries
	// that id as its address_id and is to some other address (the +tag form, whatever
	// its placeholder); the reply draft to it is from the email of that id.
	var accountID, accountEmail string
	type read struct {
		From      struct{ Address string }
		To        []struct{ Address string }
		AddressID string `json:"address_id"`
	}
	var reads []read
	for _, e := range loaded.Entries() {
		res, _ := loaded.Lookup(e)
		switch {
		case slices.Contains(e, "addresses"):
			var l struct{ Addresses []struct{ ID, Email string } }
			if err := json.Unmarshal(res.Stdout, &l); err != nil || len(l.Addresses) != 1 {
				t.Fatalf("the address list: %v", err)
			}
			accountID, accountEmail = l.Addresses[0].ID, l.Addresses[0].Email
		case slices.Contains(e, "get"):
			var m read
			if err := json.Unmarshal(res.Stdout, &m); err != nil || len(m.To) != 1 {
				t.Fatalf("a read: %v", err)
			}
			reads = append(reads, m)
		}
	}
	var plusParents, draftsToIt int
	for _, m := range reads {
		switch {
		case m.From.Address != accountEmail && m.To[0].Address != accountEmail:
			plusParents++ // from outside, to something that is not the address of the account
			if m.AddressID != accountID {
				t.Errorf("the plus-alias parent has address_id %q, the account's id is %q", m.AddressID, accountID)
			}
		case m.From.Address == accountEmail && m.To[0].Address == accountEmail:
			draftsToIt++
		}
	}
	// Four reads of drafts, from the address, and one read of a parent to another
	// address than the account's.
	if plusParents != 1 || draftsToIt != 4 {
		t.Fatalf("%d plus-alias parents, %d drafts from the account's address", plusParents, draftsToIt)
	}
}

// What the plus-alias parent and its reply draft must show, or nothing is sent.
func TestStageFourWithAPlusAliasParentStopsBeforeSendingWhatItDoesNotShow(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	get := func(id string) []string { a, _ := b.Get(id); return a }
	own := []string{person}
	for name, c := range map[string]struct {
		argv   []string
		answer string
		want   string
		calls  int
	}{
		"a parent that arrived on the address itself":     {get(plusParent4), fourMessage(plusParent4, external, own, nil, nil, m2), "did not arrive on a +tag form", 3},
		"a parent that arrived on another +tag form":      {get(plusParent4), fourMessage(plusParent4, external, []string{"other+tag@mail.synthetic.test"}, nil, nil, m2), "did not arrive on a +tag form", 3},
		"a parent with the +tag form only in cc":          {get(plusParent4), fourMessage(plusParent4, external, own, []string{plusForm}, nil, m2), "did not arrive on a +tag form", 3},
		"a parent from the profile's own address":         {get(plusParent4), fourMessage(plusParent4, person, []string{plusForm}, nil, nil, m2), "from one of the profile's own addresses", 3},
		"a parent with no address id":                     {get(plusParent4), fourMessage(plusParent4, external, []string{plusForm}, nil, nil, ""), "carries no address id", 3},
		"a parent that is another message":                {get(plusParent4), fourMessage(parent4, external, []string{plusForm}, nil, nil, m2), "is not that message", 3},
		"a reply from the +tag form":                      {get(draftD), fourMessage(draftD, plusForm, own, nil, nil, m2), "not from the address the message it answers arrived on", 11},
		"a reply to someone outside":                      {get(draftD), fourMessage(draftD, person, []string{external}, nil, nil, m2), "not one of the profile's own", 11},
		"a reply to the +tag form that is not an address": {get(draftD), fourMessage(draftD, person, []string{plusForm}, nil, nil, m2), "not one of the profile's own", 11},
	} {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageFourPlusRuns(t, b)
		i := slices.IndexFunc(runs, func(r fakebackend.Run) bool { return slices.Equal(r.Argv, c.argv) })
		runs[i].Stdout = c.answer
		f := fakebackend.New(t, runs...)
		err := Run(context.Background(), stageFourPlusConfig(f, tmp, out))
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "nothing was sent") {
			t.Errorf("%s: %v", name, err)
		}
		calls := f.Calls(t)
		if len(calls) != c.calls {
			t.Errorf("%s: %d runs, want %d", name, len(calls), c.calls)
		}
		for _, call := range calls {
			if strings.Join(commandWords(call.Argv), " ") == "mail drafts send" {
				t.Errorf("%s: a draft was sent: %q", name, call.Argv)
			}
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("%s: something was written", name)
		}
		if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
			t.Errorf("%s: the temporary directory holds %v", name, entries)
		}
	}
}

// A step that fails ends a run with a plus-alias parent too, and runs nothing after it.
func TestStageFourWithAPlusAliasParentThatFailsAtAnyStepRunsNothingAfterIt(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for step := range plusCount {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageFourPlusRuns(t, b)
		runs[step].Stdout, runs[step].Stderr, runs[step].Exit = "", "Error: the backend said no\n", 5
		f := fakebackend.New(t, runs...)
		err := Run(context.Background(), stageFourPlusConfig(f, tmp, out))
		if err == nil || !strings.Contains(err.Error(), "nothing was kept") {
			t.Errorf("step %d: %v", step, err)
			continue
		}
		if sends := step >= plusSendA; sends != strings.Contains(err.Error(), "may have been sent") {
			t.Errorf("step %d: %v", step, err)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("step %d: something was written: %v", step, statErr)
		}
		if n := len(f.Calls(t)); n != step+1 {
			t.Errorf("step %d: %d runs, the failing one must be the last", step, n)
		}
	}
}

// The plus-alias parent is only for a stage-4 run and has to be a full id, which is
// checked before any run of the backend.
func TestStageFourPlusParentIsOnlyForStageFourAndHasToBeAFullID(t *testing.T) {
	if err := Run(context.Background(), Config{Backend: "x", Out: "x", Profile: "p", PlusParent: plusParent4}); err == nil {
		t.Error("a plus-alias parent was accepted without --stage4")
	}
	code, out, errOut := cli(t, nil, "--plus-parent", plusParent4, "p")
	if code != 2 || out != "" || !strings.Contains(errOut, "--plus-parent") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	b := protoncmd.Builder{Profile: "test-profile"}
	for _, plus := range []string{"a subject to search for", "short", "-x"} {
		f := fakebackend.New(t, stageFourPlusRuns(t, b)...)
		cfg := stageFourPlusConfig(f, t.TempDir(), filepath.Join(t.TempDir(), "out"))
		cfg.PlusParent = plus
		if err := Run(context.Background(), cfg); err == nil || len(f.Calls(t)) != 0 {
			t.Errorf("%q: %v, %d runs", plus, err, len(f.Calls(t)))
		}
	}
}

func TestIsPlusFormOf(t *testing.T) {
	for addr, want := range map[string]bool{
		"me+tag@x.test":   true,
		"ME+Tag@X.test":   true,
		"me+a+b@x.test":   true,
		"me@x.test":       false,
		"me+@x.test":      false,
		"you+tag@x.test":  false,
		"me+tag@y.test":   false,
		"meme+tag@x.test": false,
		"not an address":  false,
	} {
		if got := isPlusFormOf(addr, "me@x.test"); got != want {
			t.Errorf("%q: %v, want %v", addr, got, want)
		}
	}
}
