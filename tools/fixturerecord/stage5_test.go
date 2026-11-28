package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/fixtures"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
)

// Synthetic: the folder and the label of the account's own that the filter files
// into (the label is labelID and labelName of stage 2), the ids of the two filters
// and of the message.
const (
	folderID, folderName = "c3ludGgtZm9sZGVyLTAwMDEtYWJjZGVmZ2hp", "Synthetic Own Folder"
)

var filterA, filterB, message5 = offlineID("c3ludGgtZmlsdGVyLWEtMDAwMS1hYmNkZWZn"), offlineID("c3ludGgtZmlsdGVyLWItMDAwMS1hYmNkZWZn"), offlineID("c3ludGgtbWVzc2FnZS0wMDAxLWFiY2RlZmdo")

const folderList = `{"count":1,"folders":[{"color":"#00ff00","id":"` + folderID + `","name":"` + folderName + `","type":3}],"total":1}`

// The runs of a stage-5 recording, in the order the recorder runs them.
const (
	stepFilterList = iota
	stepFAddresses
	stepFFolders
	stepFLabels
	stepCreateA
	stepGetFilterA
	stepUpdateA
	stepDisableA
	stepEnableA
	stepCreateB
	stepReorder
	stepSendMessage
	stepApply
	stepSearch
	stepDisableBoth
	stepFiveCount
)

func filterResult(action string, ids ...string) string {
	m := map[string]any{"action": action, "count": len(ids), "dry_run": false, "kind": "filter"}
	if len(ids) > 0 {
		m["ids"] = ids
	}
	if len(ids) == 1 {
		m["name"] = subject + " filter A"
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// filterGet is "filters get" of the first filter as it must read right after it was made.
func filterGet(id, name string, status int, value string) string {
	return `{"id":"` + id + `","name":"` + name + `","status":` + strconv.Itoa(status) + `,"version":2,"sieve":"require [\"fileinto\"]; # ` + value + `","rule":{"conditions":[{"field":"subject","comparator":"contains","value":"` + value + `"}],"labels":["` + folderName + `","` + labelName + `"]}}`
}

func messageList(labels ...string) string {
	quoted, _ := json.Marshal(labels)
	return `{"count":1,"has_more":false,"messages":[{"id":"` + message5 + `","conversation_id":"` + thread + `","subject":"` + subject + `","from_name":"` + person + `","from_address":"` + person +
		`","unread":0,"num_attachments":0,"labels":` + string(quoted) + `,"size":1024}],"total":1}`
}

func stageFiveRuns(t *testing.T, b protoncmd.Builder) []fakebackend.Run {
	t.Helper()
	cond := []protoncmd.FilterCondition{{Field: protoncmd.FieldSubject, Comparator: protoncmd.Contains, Value: subject}}
	createA, err := b.FilterCreate(protoncmd.FilterSpec{Name: subject + " filter A", Conditions: cond, Into: folderName, Labels: []string{labelName}})
	if err != nil {
		t.Fatal(err)
	}
	rewrite, err := b.FilterUpdate(filterA, protoncmd.FilterSpec{Name: subject + " filter A, rewritten", Conditions: cond, Into: folderName, Labels: []string{labelName}, MarkRead: true})
	if err != nil {
		t.Fatal(err)
	}
	createB, err := b.FilterCreate(protoncmd.FilterSpec{Name: subject + " filter B", Star: true,
		Conditions: []protoncmd.FilterCondition{{Field: protoncmd.FieldSubject, Comparator: protoncmd.Contains, Value: subject + " second"}}})
	if err != nil {
		t.Fatal(err)
	}
	must := func(argv []string, err error) []string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return argv
	}
	send, err := b.Send(protoncmd.SendSpec{To: []string{person}, Subject: subject, Body: sentBody})
	if err != nil {
		t.Fatal(err)
	}
	search, err := b.List(protoncmd.ListFilter{Folder: "all", Keyword: subject, Limit: listLimit})
	if err != nil {
		t.Fatal(err)
	}
	return []fakebackend.Run{
		stepFilterList:  {Argv: b.FiltersList(), Stdout: `{"count":0,"filters":[],"total":0}`},
		stepFAddresses:  {Argv: b.Addresses(), Stdout: addressList},
		stepFFolders:    {Argv: b.Folders(), Stdout: folderList},
		stepFLabels:     {Argv: b.Labels(), Stdout: labelList},
		stepCreateA:     {Argv: createA, Stdout: filterResult("created", filterA)},
		stepGetFilterA:  {Argv: must(b.FilterGet(filterA)), Stdout: filterGet(filterA, subject+" filter A", 1, subject)},
		stepUpdateA:     {Argv: rewrite, Stdout: filterResult("updated", filterA)},
		stepDisableA:    {Argv: must(b.FilterDisable(filterA)), Stdout: filterResult("disabled", filterA)},
		stepEnableA:     {Argv: must(b.FilterEnable(filterA)), Stdout: filterResult("enabled", filterA)},
		stepCreateB:     {Argv: createB, Stdout: filterResult("created", filterB)},
		stepReorder:     {Argv: must(b.FilterReorder(filterB, filterA)), Stdout: filterResult("reordered", filterA, filterB)},
		stepSendMessage: {Argv: send.Argv, Stdout: result("sent", message5)},
		stepApply:       {Argv: must(b.FilterApply(filterA)), Stdout: `{"action":"applied","count":1,"dry_run":false,"kind":"filter","name":"` + subject + ` filter A"}`},
		stepSearch:      {Argv: search, Stdout: messageList("0", "5", folderID, labelID)},
		stepDisableBoth: {Argv: must(b.FilterDisable(filterA, filterB)), Stdout: filterResult("disabled", filterA, filterB)},
	}
}

func stageFiveConfig(f *fakebackend.Fake, tmp, out string, progress *bytes.Buffer) Config {
	cfg := Config{Backend: f.Exe, Profile: "test-profile", Stage5: true, Out: out, TempDir: tmp, Rand: strings.NewReader(nonceBytes), Sleep: func(time.Duration) {}}
	if progress != nil {
		cfg.Progress = progress
	}
	return cfg
}

func TestStageFiveRunsTheFilterCommandsInOrderAndActsOnlyOnItsOwnFilters(t *testing.T) {
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	b := protoncmd.Builder{Profile: "test-profile"}
	f := fakebackend.New(t, stageFiveRuns(t, b)...)
	var progress bytes.Buffer
	if err := Run(context.Background(), stageFiveConfig(f, tmp, out, &progress)); err != nil {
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
		for _, a := range c.Argv {
			if flag, _, _ := strings.Cut(a, "="); flag == "--sieve" || flag == "--disabled" || flag == "--yes" || flag == "--all" || a == "delete" {
				t.Errorf("%q in %q", a, c.Argv)
			}
		}
		// Nothing is acted on by id but the two filters the run made.
		if i := slices.Index(c.Argv, "--"); i >= 0 {
			for _, id := range c.Argv[i+1:] {
				if !slices.Contains([]string{filterA, filterB}, id) {
					t.Errorf("%s acts on %q, which this run did not make", words[len(words)-1], id)
				}
			}
		}
	}
	want := []string{"mail settings filters list", "mail settings addresses list", "mail settings folders list", "mail settings labels list",
		"mail settings filters create", "mail settings filters get", "mail settings filters update", "mail settings filters disable", "mail settings filters enable",
		"mail settings filters create", "mail settings filters reorder", "mail messages send", "mail settings filters apply", "mail messages list",
		"mail settings filters disable"}
	if !slices.Equal(words, want) || len(calls) != stepFiveCount {
		t.Fatalf("runs:\n got %q\nwant %q", words, want)
	}
	// The first filter files by NAME (the backend writes the name into the script),
	// into the folder and with the label, and matches the token of this run only.
	createA := calls[stepCreateA].Argv
	for _, a := range []string{"--name=" + subject + " filter A", "--match=all", "--if=subject contains " + subject, "--into=" + folderName, "--label=" + labelName} {
		if !slices.Contains(createA, a) {
			t.Errorf("create of the first filter lacks %q: %q", a, createA)
		}
	}
	if slices.ContainsFunc(createA, func(a string) bool { return strings.Contains(a, folderID) || strings.Contains(a, labelID) }) {
		t.Errorf("an id was passed where the backend takes a name: %q", createA)
	}
	// The second filter cannot match the message of the run.
	createB := calls[stepCreateB].Argv
	if !slices.Contains(createB, "--if=subject contains "+subject+" second") || !slices.Contains(createB, "--star=true") {
		t.Errorf("create of the second filter: %q", createB)
	}
	// An update carries the whole rule again, and the second filter goes first.
	for _, a := range []string{"--if=subject contains " + subject, "--into=" + folderName, "--label=" + labelName, "--mark-read=true"} {
		if !slices.Contains(calls[stepUpdateA].Argv, a) {
			t.Errorf("update lacks %q: %q", a, calls[stepUpdateA].Argv)
		}
	}
	last := func(i int) []string { argv := calls[i].Argv; return argv[slices.Index(argv, "--")+1:] }
	if !slices.Equal(last(stepReorder), []string{filterB, filterA}) || !slices.Equal(last(stepApply), []string{filterA}) || !slices.Equal(last(stepDisableBoth), []string{filterA, filterB}) {
		t.Errorf("reorder %q, apply %q, final disable %q", last(stepReorder), last(stepApply), last(stepDisableBoth))
	}
	// The message goes to the account's own address and to nobody else.
	send := calls[stepSendMessage]
	if !slices.Contains(send.Argv, "--to="+person) || send.Stdin != sentBody || slices.ContainsFunc(send.Argv, func(a string) bool {
		return strings.HasPrefix(a, "--cc") || strings.HasPrefix(a, "--bcc") || a == "--to="+folderName
	}) || strings.Count(strings.Join(send.Argv, " "), "--to=") != 1 {
		t.Errorf("send: %q, stdin %q", send.Argv, send.Stdin)
	}
	// What the apply is looked at with: the token, in every folder.
	if !slices.Contains(calls[stepSearch].Argv, "--keyword="+subject) || !slices.Contains(calls[stepSearch].Argv, "--folder=all") {
		t.Errorf("search: %q", calls[stepSearch].Argv)
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("the temporary directory holds %v", entries)
	}
	p := progress.String()
	for _, w := range []string{`the messages of this run have the subject "` + subject + `"`, "in the folder: yes; with the label: yes", "leak lint is clean"} {
		if !strings.Contains(p, w) {
			t.Errorf("progress lacks %q: %q", w, p)
		}
	}
	if strings.Contains(p, "NOT") {
		t.Errorf("progress: %q", p)
	}

	set := filepath.Join(out, fixtures.FixturesDir)
	files := readFiles(t, out)
	for _, o := range []string{filterA, filterB, message5, folderID, folderName, labelID, labelName, subject, "0123456789ab", person, "test-profile", tmp} {
		if strings.Contains(files, o) {
			t.Errorf("an original value reached the output: %q", o)
		}
	}
	if findings, err := fixtures.LintSet(set); err != nil || len(findings) != 0 {
		t.Errorf("the output fails the leak lint: %v %v", findings, err)
	}
	loaded, err := fixtures.Load(set)
	if err != nil {
		t.Fatal(err)
	}
	// The same arguments are recorded once (the last run wins): fifteen runs, fifteen entries.
	if len(loaded.Entries()) != stepFiveCount {
		t.Errorf("the output holds %d entries, want %d", len(loaded.Entries()), stepFiveCount)
	}
}

// A message the filter did not touch is the answer, not a failure of the recording:
// the run waits the whole of its time, says so, and keeps the last look.
func TestStageFiveKeepsTheRecordingAndSaysSoWhenTheFilterDidNotTouchTheMessage(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for name, labels := range map[string][]string{
		"nothing":      {"0", "5"},
		"only folder":  {"0", "5", folderID},
		"only a label": {"0", "5", labelID},
	} {
		runs := stageFiveRuns(t, b)
		runs[stepSearch].Stdout = messageList(labels...)
		f := fakebackend.New(t, runs...)
		var progress bytes.Buffer
		var waits int
		cfg := stageFiveConfig(f, t.TempDir(), filepath.Join(t.TempDir(), "out"), &progress)
		cfg.Sleep = func(d time.Duration) {
			waits++
			if d != effectWait {
				t.Errorf("waited %v", d)
			}
		}
		if err := Run(context.Background(), cfg); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if waits != effectAttempts-1 || len(f.Calls(t)) != stepFiveCount-1+effectAttempts {
			t.Errorf("%s: %d waits, %d runs", name, waits, len(f.Calls(t)))
		}
		if !strings.Contains(progress.String(), "did NOT do all it was asked") || !strings.Contains(progress.String(), "NO") {
			t.Errorf("%s: progress %q", name, progress.String())
		}
		// The last of the runs of the final disable still happens.
		calls := f.Calls(t)
		if !slices.Contains(calls[len(calls)-1].Argv, "disable") {
			t.Errorf("%s: the run did not end with the disable: %q", name, calls[len(calls)-1].Argv)
		}
	}
}

func TestStageFiveStopsWhenItNeverFindsTheMessage(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for name, answer := range map[string]string{
		"an empty list":       `{"count":0,"has_more":false,"messages":[],"total":0}`,
		"another subject":     strings.Replace(messageList("0"), subject, "fixturerecord ffffffffffff", 1),
		"not a message list ": `[]`,
	} {
		runs := stageFiveRuns(t, b)
		runs[stepSearch].Stdout = answer
		f := fakebackend.New(t, runs...)
		out := filepath.Join(t.TempDir(), "out")
		err := Run(context.Background(), stageFiveConfig(f, t.TempDir(), out, nil))
		if err == nil || !strings.Contains(err.Error(), "nothing was kept") {
			t.Errorf("%s: %v", name, err)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("%s: something was written", name)
		}
		for _, c := range f.Calls(t) {
			if slices.Equal(c.Argv, runs[stepDisableBoth].Argv) {
				t.Errorf("%s: the run went on past the search", name)
			}
		}
	}
}

// What the run needs of the account is checked before the first filter is made.
func TestStageFiveStopsBeforeItChangesAnythingWithoutWhatItNeeds(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for name, c := range map[string]struct {
		step   int
		answer string
		mut    func(*Config)
		want   string
		calls  int
	}{
		"no filters array":           {stepFilterList, `[]`, nil, "no filters array", 1},
		"no address that can send":   {stepFAddresses, strings.Replace(addressList, `"send":1`, `"send":0`, 1), nil, "no address that can send", 2},
		"not a folder list":          {stepFFolders, `[]`, nil, "no folders array", 3},
		"no folder of its own":       {stepFFolders, `{"count":0,"folders":[],"total":0}`, nil, "no folder of its own", 3},
		"not a label list":           {stepFLabels, `[]`, nil, "no labels array", 4},
		"no label of its own":        {stepFLabels, `{"count":0,"labels":[],"total":0}`, nil, "no label of its own", 4},
		"another folder than listed": {stepFFolders, folderList, func(c *Config) { c.Folder = "Another" }, "no folder of the name given", 3},
		"another label than listed":  {stepFLabels, labelList, func(c *Config) { c.Label = "Another" }, "no label of the name given", 4},
		"a folder with a line break": {stepFFolders, strings.Replace(folderList, folderName, `Own\nFolder`, 1), nil, "control character", 4},
	} {
		runs := stageFiveRuns(t, b)
		runs[c.step].Stdout = c.answer
		f := fakebackend.New(t, runs...)
		out := filepath.Join(t.TempDir(), "out")
		cfg := stageFiveConfig(f, t.TempDir(), out, nil)
		if c.mut != nil {
			c.mut(&cfg)
		}
		err := Run(context.Background(), cfg)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
		calls := f.Calls(t)
		if len(calls) != c.calls {
			t.Errorf("%s: %d runs, want %d", name, len(calls), c.calls)
		}
		for _, call := range calls {
			if w := strings.Join(commandWords(call.Argv), " "); w == "mail settings filters create" || w == "mail messages send" {
				t.Errorf("%s: %s ran", name, w)
			}
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("%s: something was written", name)
		}
	}
}

func TestStageFiveFindsTheFolderAndTheLabelByNameOrId(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for name, c := range map[string]struct{ folder, label string }{
		"names": {folderName, labelName}, "ids": {folderID, labelID}, "the first of each": {"", ""},
	} {
		f := fakebackend.New(t, stageFiveRuns(t, b)...)
		cfg := stageFiveConfig(f, t.TempDir(), filepath.Join(t.TempDir(), "out"), nil)
		cfg.Folder, cfg.Label = c.folder, c.label
		if err := Run(context.Background(), cfg); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Every step that fails ends the run, keeps nothing and leaves nothing after it unrun.
func TestStageFiveThatFailsAtAnyStepKeepsNothingAndRunsNothingAfterIt(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for step := range stepFiveCount {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageFiveRuns(t, b)
		runs[step].Stdout, runs[step].Stderr, runs[step].Exit = "", "Error: the backend said no\n", 5
		f := fakebackend.New(t, runs...)
		err := Run(context.Background(), stageFiveConfig(f, tmp, out, nil))
		if err == nil || !strings.Contains(err.Error(), "nothing was kept") {
			t.Errorf("step %d: %v", step, err)
			continue
		}
		if step == stepSendMessage && !strings.Contains(err.Error(), "may have been sent") {
			t.Errorf("step %d: the failed send does not say the message may have been sent: %v", step, err)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("step %d: something was written", step)
		}
		if n := len(f.Calls(t)); n != step+1 {
			t.Errorf("step %d: %d runs, the failing one must be the last", step, n)
		}
	}
}

func TestStageFiveRefusesAnAnswerThatIsNotWhatWasAskedFor(t *testing.T) {
	b := protoncmd.Builder{Profile: "test-profile"}
	for name, c := range map[string]struct {
		step   int
		answer string
	}{
		"a create that printed updated":        {stepCreateA, filterResult("updated", filterA)},
		"a create with no id":                  {stepCreateA, filterResult("created")},
		"a create with a short id":             {stepCreateA, filterResult("created", "short")},
		"a create with two ids":                {stepCreateA, filterResult("created", filterA, filterB)},
		"a read of another filter":             {stepGetFilterA, filterGet(filterB, subject+" filter A", 1, subject)},
		"a read of a filter with another name": {stepGetFilterA, filterGet(filterA, "x", 1, subject)},
		"a read of a disabled filter":          {stepGetFilterA, filterGet(filterA, subject+" filter A", 0, subject)},
		"a read of another condition":          {stepGetFilterA, filterGet(filterA, subject+" filter A", 1, "other")},
		"a read of a script":                   {stepGetFilterA, `{"id":"` + filterA + `","name":"` + subject + ` filter A","status":1,"version":2,"sieve":"x"}`},
		"a read with no label":                 {stepGetFilterA, strings.Replace(filterGet(filterA, subject+" filter A", 1, subject), `,"`+labelName+`"`, ``, 1)},
		"a read with the label first":          {stepGetFilterA, strings.Replace(filterGet(filterA, subject+" filter A", 1, subject), `"`+folderName+`","`+labelName+`"`, `"`+labelName+`","`+folderName+`"`, 1)},
		"a read that already marks read":       {stepGetFilterA, strings.Replace(filterGet(filterA, subject+" filter A", 1, subject), `"labels"`, `"mark_read":true,"labels"`, 1)},
		"an update of nothing":                 {stepUpdateA, filterResult("updated")},
		"an update that printed created":       {stepUpdateA, filterResult("created", filterA)},
		"a disable of the other filter":        {stepDisableA, filterResult("disabled", filterB)},
		"an enable that was a dry run":         {stepEnableA, strings.Replace(filterResult("enabled", filterA), `"dry_run":false`, `"dry_run":true`, 1)},
		"a reorder of one filter":              {stepReorder, filterResult("reordered", filterB)},
		"an apply of nothing":                  {stepApply, `{"action":"applied","count":0,"dry_run":false,"kind":"filter"}`},
		"a final disable of one":               {stepDisableBoth, filterResult("disabled", filterA)},
	} {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		runs := stageFiveRuns(t, b)
		runs[c.step].Stdout = c.answer
		f := fakebackend.New(t, runs...)
		err := Run(context.Background(), stageFiveConfig(f, tmp, out, nil))
		if err == nil || !strings.Contains(err.Error(), "nothing was kept") && !strings.Contains(err.Error(), "the filter exists") {
			t.Errorf("%s: %v", name, err)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("%s: something was written", name)
		}
		if n := len(f.Calls(t)); n != c.step+1 {
			t.Errorf("%s: %d runs, want %d", name, n, c.step+1)
		}
	}
}

func TestStageFiveNeedsAProfileAndKnowsItsFlags(t *testing.T) {
	for name, cfg := range map[string]Config{
		"offline":             {Backend: "x", Out: "x", Offline: true, Stage5: true},
		"stage 2":             {Backend: "x", Out: "x", Profile: "p", Stage2: true, Stage5: true},
		"stage 3":             {Backend: "x", Out: "x", Profile: "p", Stage3: true, Stage5: true},
		"stage 4":             {Backend: "x", Out: "x", Profile: "p", Stage4: true, Parent: parent4, Stage5: true},
		"nobody":              {Backend: "x", Out: "x", Stage5: true},
		"a folder alone":      {Backend: "x", Out: "x", Profile: "p", Folder: "F"},
		"a folder in stage 2": {Backend: "x", Out: "x", Profile: "p", Stage2: true, Folder: "F"},
		"a label alone":       {Backend: "x", Out: "x", Profile: "p", Label: "L"},
	} {
		if err := Run(context.Background(), cfg); err == nil {
			t.Errorf("%s: a stage-5 recording was accepted", name)
		}
	}
	for name, args := range map[string][]string{
		"stage 5 and stage 2":       {"--stage5", "--stage2", "p"},
		"stage 5 and stage 3":       {"--stage5", "--stage3", "p"},
		"stage 5 and stage 4":       {"--stage5", "--stage4", "--parent", parent4, "p"},
		"stage 5 and offline":       {"--stage5", "--offline"},
		"stage 5 without a profile": {"--stage5"},
		"a folder without stage 5":  {"--folder", "F", "p"},
		"a folder in stage 2":       {"--stage2", "--folder", "F", "p"},
		"a label with no stage":     {"--label", "L", "p"},
		"a label in stage 3":        {"--stage3", "--label", "L", "p"},
	} {
		code, out, errOut := cli(t, nil, args...)
		if code != 2 || out != "" || !strings.Contains(errOut, "usage: fixturerecord") || !strings.Contains(errOut, "--stage5") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, out, errOut)
		}
	}
}

func TestPickOwnTakesTheFirstOrTheNamedOneAndNeverAnythingWithoutAnIdAndAName(t *testing.T) {
	list := json.RawMessage(`{"folders":[{"id":"","name":"No id"},{"id":"i1","name":""},{"id":"i2","name":"Two"},{"id":"i3","name":"Three"}]}`)
	for want, expect := range map[string][2]string{"": {"i2", "Two"}, "Three": {"i3", "Three"}, "i3": {"i3", "Three"}, "Two": {"i2", "Two"}} {
		id, name, err := pickOwn(list, "folders", want)
		if err != nil || id != expect[0] || name != expect[1] {
			t.Errorf("%q: %q %q %v", want, id, name, err)
		}
	}
	for want, msg := range map[string]string{"Four": "no folder of the name given", "No id": "no folder of the name given"} {
		if _, _, err := pickOwn(list, "folders", want); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%q: %v", want, err)
		}
	}
	if _, _, err := pickOwn(json.RawMessage(`{"labels":[]}`), "labels", ""); err == nil || !strings.Contains(err.Error(), "no label of its own") {
		t.Errorf("an empty list: %v", err)
	}
	if _, _, err := pickOwn(json.RawMessage(`{"folders":[]}`), "labels", ""); err == nil || !strings.Contains(err.Error(), "no labels array") {
		t.Errorf("another list: %v", err)
	}
}
