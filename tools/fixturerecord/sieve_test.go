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

// Synthetic: the ids of the filter the account had before the run, of the two the run
// makes and of the message on the account, and the name of the sender profile.
var (
	otherFilter = offlineID("c3ludGgtZmlsdGVyLW8tMDAwMS1hYmNkZWZn")
	vacationID  = offlineID("c3ludGgtZmlsdGVyLXYtMDAwMS1hYmNkZWZn")
	expireID    = offlineID("c3ludGgtZmlsdGVyLWUtMDAwMS1hYmNkZWZn")
	incomingID  = offlineID("c3ludGgtaW5jb21pbmctMDAwMS1hYmNkZWZn")
	replyHereID = offlineID("c3ludGgtcmVwbHktaC0wMDAxLWFiY2RlZmdo")
	replyAtID   = offlineID("c3ludGgtcmVwbHktdC0wMDAxLWFiY2RlZmdo")
	sentID      = offlineID("c3ludGgtc2VudC1zLTAwMDEtYWJjZGVmZ2hp")
)

const senderProfile = "test-sender"

var sieveScript = scriptsFor(subject)

func svResult(action string, ids ...string) string {
	m := map[string]any{"action": action, "count": len(ids), "dry_run": false, "kind": "filter"}
	if len(ids) > 0 && action != "applied" {
		m["ids"] = ids
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func svList(statuses ...[2]string) string {
	var fs []map[string]any
	for _, s := range statuses {
		st, _ := strconv.Atoi(s[1])
		fs = append(fs, map[string]any{"id": s[0], "name": "Synthetic name of " + s[0][:12], "status": st, "version": 2})
	}
	b, _ := json.Marshal(map[string]any{"count": len(fs), "filters": fs, "total": len(fs)})
	return string(b)
}

func svGet(id, name, script string, status int) string {
	b, _ := json.Marshal(map[string]any{"id": id, "name": name, "status": status, "version": 2, "sieve": script})
	return string(b)
}

func svMessages(m ...listedMessage) string {
	out := []map[string]any{}
	for _, x := range m {
		out = append(out, map[string]any{"id": x.ID, "conversation_id": thread, "subject": x.Subject, "from_name": person, "from_address": person,
			"time": 1893456000, "unread": 1, "num_attachments": 0, "labels": x.Labels, "size": 1024})
	}
	b, _ := json.Marshal(map[string]any{"count": len(out), "has_more": false, "messages": out, "page": 0, "page_size": 5, "total": len(out)})
	return string(b)
}

func svMessage(expires bool) string {
	m := map[string]any{"id": incomingID, "subject": subject, "mime_type": "text/plain", "body": "Synthetic message body."}
	if expires {
		m["expires"] = 1893459999
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// sieveCase says what the account and Proton do in one run.
type sieveCase struct {
	expires, replyHere, replyThere bool // what the look at the filters' effects finds
	staysExpiring                  int  // how many reads after the apply still show an expiry
	noIncoming                     bool // the message never shows up on the account
}

var allWell = sieveCase{expires: true, replyHere: true, replyThere: true}

// sieveRuns is what the fake answers to a sieve recording, in the order the recorder
// runs it. A fake keeps one answer for one argument list and a sieve run asks some
// of them more than once, so the runs are served one by one (see seqFake).
func sieveRuns(t *testing.T, b, sender protoncmd.Builder, c sieveCase) []fakebackend.Run {
	t.Helper()
	mk := func(cmd protoncmd.Command, err error) []string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return cmd.Argv
	}
	must := func(argv []string, err error) []string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return argv
	}
	order := func(v, e string) string {
		return svList([2]string{otherFilter, "1"}, [2]string{vacationID, v}, [2]string{expireID, e})
	}
	here, err := b.List(protoncmd.ListFilter{Folder: "all", Keyword: subject, Limit: listLimit})
	if err != nil {
		t.Fatal(err)
	}
	there, err := sender.List(protoncmd.ListFilter{Folder: "inbox", Keyword: subject, Limit: listLimit})
	if err != nil {
		t.Fatal(err)
	}
	list := b.FiltersList()
	get := func(id string) []string { return must(b.FilterGet(id)) }
	nameV, nameV2, nameE, nameBad := subject+" vacation", subject+" vacation, changed", subject+" expire", subject+" invalid"
	runs := []fakebackend.Run{
		{Argv: list, Stdout: svList([2]string{otherFilter, "1"})},
		{Argv: b.Addresses(), Stdout: addressList},
		{Argv: mk(b.FilterCreateSieve(nameV, sieveScript.vacation)), Stdout: svResult("created", vacationID)},
		{Argv: get(vacationID), Stdout: svGet(vacationID, nameV, sieveScript.vacation, 1)},
		{Argv: mk(b.FilterCreateSieve(nameE, sieveScript.expire)), Stdout: svResult("created", expireID)},
		{Argv: get(expireID), Stdout: svGet(expireID, nameE, sieveScript.expire, 1)},
		{Argv: list, Stdout: order("1", "1")},
		{Argv: mk(b.FilterUpdateSieve(vacationID, sieveScript.changedVacation, nameV2)), Stdout: svResult("updated", vacationID)},
		{Argv: get(vacationID), Stdout: svGet(vacationID, nameV2, sieveScript.changedVacation, 1)},
		{Argv: list, Stdout: order("1", "1")},
		{Argv: mk(b.FilterCreateSieve(nameBad, sieveScript.invalid)), Stderr: "Error: [HTTP 400] 2001: Synthetic refusal of a script.\n", Exit: 1},
		{Argv: list, Stdout: order("1", "1")},
		{Argv: mk(sender.Send(protoncmd.SendSpec{To: []string{person}, Subject: subject, Body: sentBody})), Stdout: result("sent", sentID)},
	}
	// The looks: one per attempt, until the three effects are seen. The read of the
	// message in full is made while its expiry has not been seen.
	expiry := false
	for attempt := 0; attempt < sieveAttempts; attempt++ {
		var mine []listedMessage
		if !c.noIncoming {
			mine = append(mine, listedMessage{ID: incomingID, Subject: subject, Labels: []string{"0", "5"}})
		}
		if c.replyHere {
			mine = append(mine, listedMessage{ID: replyHereID, Subject: sieveScript.reply, Labels: []string{"2", "5", "7"}})
		}
		var theirs []listedMessage
		if c.replyThere {
			theirs = append(theirs, listedMessage{ID: replyAtID, Subject: sieveScript.reply, Labels: []string{"0", "5"}})
		}
		runs = append(runs, fakebackend.Run{Argv: here, Stdout: svMessages(mine...)}, fakebackend.Run{Argv: there, Stdout: svMessages(theirs...)})
		if !c.noIncoming && !expiry {
			runs = append(runs, fakebackend.Run{Argv: must(b.Get(incomingID)), Stdout: svMessage(c.expires)})
			expiry = c.expires
		}
		if !c.noIncoming && expiry && c.replyHere && c.replyThere {
			break
		}
	}
	runs = append(runs,
		fakebackend.Run{Argv: mk(b.FilterUpdateSieve(expireID, sieveScript.unexpire, "")), Stdout: svResult("updated", expireID)},
		fakebackend.Run{Argv: must(b.FilterApply(expireID)), Stdout: svResult("applied", expireID)})
	if !c.noIncoming {
		for read := 0; read < clearAttempts; read++ {
			set := read < c.staysExpiring
			runs = append(runs, fakebackend.Run{Argv: must(b.Get(incomingID)), Stdout: svMessage(set)})
			if !set {
				break
			}
		}
	}
	if !c.noIncoming && c.staysExpiring >= clearAttempts {
		return runs // the run stops there
	}
	return append(runs,
		fakebackend.Run{Argv: must(b.FilterDisable(vacationID, expireID)), Stdout: svResult("disabled", vacationID, expireID)},
		fakebackend.Run{Argv: list, Stdout: order("0", "0")})
}

// seqFake is a fake backend that gives the runs one at a time, in order: the answer
// for the next run is put in place when the recorder says it ran the one before (a
// line of progress that starts with "ran "), so every run must be exactly the one
// that was expected in that place or the backend says nothing was recorded for it.
type seqFake struct {
	*fakebackend.Fake
	t    *testing.T
	runs []fakebackend.Run
	next int
	buf  *bytes.Buffer
}

func newSeqFake(t *testing.T, runs []fakebackend.Run) *seqFake {
	t.Helper()
	return &seqFake{Fake: fakebackend.New(t, runs[0]), t: t, runs: runs}
}

func (s *seqFake) Write(p []byte) (int, error) {
	if s.buf != nil {
		_, _ = s.buf.Write(p)
	}
	if bytes.HasPrefix(p, []byte("ran ")) && s.next+1 < len(s.runs) {
		s.next++
		s.Answer(s.t, s.runs[s.next])
	}
	return len(p), nil
}

func sieveConfig(f *seqFake, tmp, out string, progress *bytes.Buffer, waits *[]time.Duration) Config {
	f.buf = progress
	return Config{Backend: f.Exe, Profile: "test-profile", Sieve: true, Sender: senderProfile, Out: out, TempDir: tmp, Rand: strings.NewReader(nonceBytes), Progress: f,
		Sleep: func(d time.Duration) {
			if waits != nil {
				*waits = append(*waits, d)
			}
		}}
}

func runSieve(t *testing.T, runs []fakebackend.Run) (*seqFake, string, string, error) {
	t.Helper()
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	f := newSeqFake(t, runs)
	var progress bytes.Buffer
	err := Run(context.Background(), sieveConfig(f, tmp, out, &progress, nil))
	return f, out, progress.String(), err
}

func sieveBuilders() (protoncmd.Builder, protoncmd.Builder) {
	return protoncmd.Builder{Profile: "test-profile"}, protoncmd.Builder{Profile: senderProfile}
}

func TestSieveRunMakesTwoFiltersFromScriptsChangesOneAndActsOnlyOnItsOwn(t *testing.T) {
	b, sender := sieveBuilders()
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	f := newSeqFake(t, sieveRuns(t, b, sender, allWell))
	var progress bytes.Buffer
	var waits []time.Duration
	if err := Run(context.Background(), sieveConfig(f, tmp, out, &progress, &waits)); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	var words []string
	for _, c := range calls {
		stageOne(t, c.Argv, true)
		w := strings.Join(commandWords(c.Argv), " ")
		words = append(words, w)
		for _, a := range c.Argv {
			if flag, _, _ := strings.Cut(a, "="); flag == "--disabled" || flag == "--yes" || flag == "--all" || a == "delete" {
				t.Errorf("%q in %q", a, c.Argv)
			}
		}
		// The sender profile starts only the send and the look at its Inbox, and the
		// first only to the address of the account that is recorded on.
		if slices.Contains(c.Argv, "--profile="+senderProfile) {
			if !slices.Contains([]string{"mail messages send", "mail messages list"}, w) {
				t.Errorf("the sender profile started %q", c.Argv)
			}
			if w == "mail messages send" && (!slices.Contains(c.Argv, "--to="+person) || strings.Count(strings.Join(c.Argv, " "), "--to=") != 1 ||
				slices.ContainsFunc(c.Argv, func(a string) bool { return strings.HasPrefix(a, "--cc") || strings.HasPrefix(a, "--bcc") })) {
				t.Errorf("the send: %q", c.Argv)
			}
		} else if !slices.Contains(c.Argv, "--profile=test-profile") {
			t.Errorf("a run on neither profile: %q", c.Argv)
		}
		// A filter or a message is only ever named by an id this run learned of.
		if i := slices.Index(c.Argv, "--"); i >= 0 {
			for _, id := range c.Argv[i+1:] {
				if !slices.Contains([]string{vacationID, expireID, incomingID}, id) {
					t.Errorf("%s acts on %q, which this run did not make or find", w, id)
				}
			}
		}
	}
	want := []string{"mail settings filters list", "mail settings addresses list",
		"mail settings filters create", "mail settings filters get", "mail settings filters create", "mail settings filters get", "mail settings filters list",
		"mail settings filters update", "mail settings filters get", "mail settings filters list",
		"mail settings filters create", "mail settings filters list",
		"mail messages send", "mail messages list", "mail messages list", "mail messages get",
		"mail settings filters update", "mail settings filters apply", "mail messages get", "mail settings filters disable", "mail settings filters list"}
	if !slices.Equal(words, want) {
		t.Fatalf("runs:\n got %q\nwant %q", words, want)
	}

	// Each script is on standard input, whole, and no argument holds any of it.
	stdinOf := func(i int) string { return calls[i].Stdin }
	for i, script := range map[int]string{2: sieveScript.vacation, 4: sieveScript.expire, 7: sieveScript.changedVacation, 10: sieveScript.invalid, 16: sieveScript.unexpire} {
		if stdinOf(i) != script || !slices.Contains(calls[i].Argv, "--sieve=-") {
			t.Errorf("run %d (%s): stdin %q, argv %q", i, words[i], stdinOf(i), calls[i].Argv)
		}
		for _, a := range calls[i].Argv {
			if strings.Contains(a, "require") || strings.Contains(a, "vacation :") || strings.Contains(a, "expire \"") {
				t.Errorf("run %d: script in an argument: %q", i, a)
			}
		}
	}
	for i, c := range calls {
		if !slices.Contains([]int{2, 4, 7, 10, 16, 12}, i) && c.Stdin != "" {
			t.Errorf("run %d (%s) has standard input %q", i, words[i], c.Stdin)
		}
	}
	// Every condition is the token of this run and nothing else, so only its own message can match.
	for _, s := range []string{sieveScript.vacation, sieveScript.changedVacation, sieveScript.expire, sieveScript.unexpire, sieveScript.invalid} {
		if strings.Count(s, "header :contains \"subject\" \""+subject+"\"") != 1 {
			t.Errorf("the condition of %q", s)
		}
	}
	// The names carry the token; the updated one has a new name, the second update keeps the name.
	for i, name := range map[int]string{2: subject + " vacation", 4: subject + " expire", 7: subject + " vacation, changed", 10: subject + " invalid"} {
		if !slices.Contains(calls[i].Argv, "--name="+name) {
			t.Errorf("run %d lacks --name=%s: %q", i, name, calls[i].Argv)
		}
	}
	if slices.ContainsFunc(calls[16].Argv, func(a string) bool { return strings.HasPrefix(a, "--name") }) {
		t.Errorf("the second update names the filter: %q", calls[16].Argv)
	}
	// The message is sent with the token as its subject, from the other account, and the
	// message is looked for on both sides by it.
	send := calls[12]
	if !slices.Contains(send.Argv, "--subject="+subject) || send.Stdin != sentBody {
		t.Errorf("send: %q, stdin %q", send.Argv, send.Stdin)
	}
	if !slices.Contains(calls[13].Argv, "--folder=all") || !slices.Contains(calls[13].Argv, "--keyword="+subject) || !slices.Contains(calls[13].Argv, "--profile=test-profile") ||
		!slices.Contains(calls[14].Argv, "--folder=inbox") || !slices.Contains(calls[14].Argv, "--keyword="+subject) || !slices.Contains(calls[14].Argv, "--profile="+senderProfile) {
		t.Errorf("the looks: %q, %q", calls[13].Argv, calls[14].Argv)
	}
	last := func(i int) []string { argv := calls[i].Argv; return argv[slices.Index(argv, "--")+1:] }
	if !slices.Equal(last(17), []string{expireID}) || !slices.Equal(last(19), []string{vacationID, expireID}) {
		t.Errorf("apply %q, final disable %q", last(17), last(19))
	}
	if len(waits) != 0 {
		t.Errorf("the run waited %v although every effect was there at the first look", waits)
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("the temporary directory holds %v", entries)
	}
	p := progress.String()
	for _, w := range []string{`the messages of this run have the subject "` + subject + `"`, "the account has 1 filters before the run",
		"the update kept the filter enabled and in its place (2 of 3)",
		"the message has an expiry: yes; the vacation reply is in Sent on the account: yes; the vacation reply is in the Inbox of the sender: yes",
		"the subject of the reply is the one of the changed script (the update took effect): yes",
		"the expiry the run set is gone from the message", "leak lint is clean"} {
		if !strings.Contains(p, w) {
			t.Errorf("progress lacks %q: %q", w, p)
		}
	}
	if strings.Contains(p, "NO") {
		t.Errorf("progress says NO although every effect was there: %q", p)
	}

	set := filepath.Join(out, fixtures.FixturesDir)
	files := readFiles(t, out)
	originals := []string{vacationID, expireID, otherFilter, incomingID, replyHereID, replyAtID, sentID, person, "test-profile", senderProfile, tmp, subject, "0123456789ab",
		vacationReply, changedVacationReply, "auto-reply", "header :contains", "vnd.proton.expire"}
	for _, o := range originals {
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
	// A fixture is keyed by its argument list: the several lists, reads of the same
	// filter and of the message are one entry each, the last.
	if n := len(loaded.Entries()); n != 15 {
		t.Errorf("the output holds %d entries, want 15", n)
	}
	// The refused script is recorded with its exit status and its error.
	var refused bool
	for _, e := range loaded.Entries() {
		if res, ok := loaded.Lookup(e); ok && res.Exit == 1 && strings.Contains(string(res.Stderr), "2001") && slices.Contains(e, "--sieve=-") {
			refused = true
		}
	}
	if !refused {
		t.Error("the refusal of the invalid script (exit 1, error 2001) is not in the output")
	}
}

// An effect of a filter that did not happen is the answer, not a failure of the
// recording: the run looks the whole of its time, says so, keeps the recording and
// still takes the expiry off and disables both filters.
func TestSieveRunKeepsTheRecordingAndSaysSoWhenAFilterDidNotDoItsPart(t *testing.T) {
	b, sender := sieveBuilders()
	for name, c := range map[string]sieveCase{
		"no expiry":      {replyHere: true, replyThere: true},
		"no reply here":  {expires: true, replyThere: true},
		"no reply there": {expires: true, replyHere: true},
		"nothing at all": {},
	} {
		tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
		f := newSeqFake(t, sieveRuns(t, b, sender, c))
		var progress bytes.Buffer
		var waits []time.Duration
		if err := Run(context.Background(), sieveConfig(f, tmp, out, &progress, &waits)); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(waits) != sieveAttempts-1 {
			t.Errorf("%s: waited %d times, want %d", name, len(waits), sieveAttempts-1)
		}
		for _, d := range waits {
			if d != effectWait {
				t.Errorf("%s: waited %v", name, d)
			}
		}
		p := progress.String()
		if !strings.Contains(p, "did NOT do all they were asked to do") || !strings.Contains(p, ": NO") {
			t.Errorf("%s: progress: %q", name, p)
		}
		calls := f.Calls(t)
		if w := strings.Join(commandWords(calls[len(calls)-2].Argv), " "); w != "mail settings filters disable" {
			t.Errorf("%s: the run ended with %q", name, w)
		}
		if findings, err := fixtures.LintSet(filepath.Join(out, fixtures.FixturesDir)); err != nil || len(findings) != 0 {
			t.Errorf("%s: %v %v", name, findings, err)
		}
	}
}

// A message that never shows up cannot be read for its expiry, so the run cannot say
// that none is left: it disables both filters and fails loudly, keeping nothing.
func TestSieveRunFailsAfterDisablingTheFiltersWhenTheMessageWasNeverFound(t *testing.T) {
	b, sender := sieveBuilders()
	c := sieveCase{noIncoming: true}
	f, out, progress, err := runSieve(t, sieveRuns(t, b, sender, c))
	if err == nil || !strings.Contains(err.Error(), "removal of its expiry could not be checked") {
		t.Fatalf("a message that was never found: %v", err)
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Errorf("something was written: %v", statErr)
	}
	calls := f.Calls(t)
	if w := strings.Join(commandWords(calls[len(calls)-2].Argv), " "); w != "mail settings filters disable" {
		t.Errorf("the filters were not disabled before the failure: %q", w)
	}
	if !strings.Contains(progress, "did NOT show up") {
		t.Errorf("progress: %q", progress)
	}
}

// The run waits for the apply, which runs in the background, and stops when the
// message keeps its expiry: Proton will delete it at its time.
func TestSieveRunWaitsForTheExpiryToGoAndStopsWhenItDoesNot(t *testing.T) {
	b, sender := sieveBuilders()
	c := allWell
	c.staysExpiring = 2
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	f := newSeqFake(t, sieveRuns(t, b, sender, c))
	var progress bytes.Buffer
	var waits []time.Duration
	if err := Run(context.Background(), sieveConfig(f, tmp, out, &progress, &waits)); err != nil {
		t.Fatal(err)
	}
	if len(waits) != 2 {
		t.Errorf("waited %v, want two waits for two reads that still show the expiry", waits)
	}

	c.staysExpiring = clearAttempts
	_, out, _, err := runSieve(t, sieveRuns(t, b, sender, c))
	if err == nil || !strings.Contains(err.Error(), "still has an expiry") {
		t.Fatalf("a message that keeps its expiry: %v", err)
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Errorf("something was written: %v", statErr)
	}
}

// Every check of the run that finds the account in a state it did not ask for stops it,
// and nothing is written.
func TestSieveRunStopsWhenWhatWasMadeIsNotWhatWasAsked(t *testing.T) {
	b, sender := sieveBuilders()
	nameV := subject + " vacation"
	for name, c := range map[string]struct {
		change func(runs []fakebackend.Run)
		want   string
	}{
		"a script read back that is not the script sent": {func(r []fakebackend.Run) {
			r[3].Stdout = svGet(vacationID, nameV, strings.TrimSuffix(sieveScript.vacation, "\n"), 1)
		}, "not the script that was sent"},
		"a read back of another name": {func(r []fakebackend.Run) {
			r[5].Stdout = svGet(expireID, "Another name", sieveScript.expire, 1)
		}, "not the filter that was made"},
		"a filter that was made disabled": {func(r []fakebackend.Run) {
			r[3].Stdout = svGet(vacationID, nameV, sieveScript.vacation, 0)
		}, "not the filter that was made"},
		"the read after the update still has the old script": {func(r []fakebackend.Run) {
			r[8].Stdout = svGet(vacationID, subject+" vacation, changed", sieveScript.vacation, 1)
		}, "not the script that was sent"},
		"an update that disabled the filter": {func(r []fakebackend.Run) {
			r[9].Stdout = svList([2]string{otherFilter, "1"}, [2]string{vacationID, "0"}, [2]string{expireID, "1"})
		}, "changed the order of the filters or whether they are enabled"},
		"an update that moved the filter": {func(r []fakebackend.Run) {
			r[9].Stdout = svList([2]string{vacationID, "1"}, [2]string{otherFilter, "1"}, [2]string{expireID, "1"})
		}, "changed the order of the filters or whether they are enabled"},
		"a list that shows a new filter disabled": {func(r []fakebackend.Run) {
			r[6].Stdout = svList([2]string{otherFilter, "1"}, [2]string{vacationID, "1"}, [2]string{expireID, "0"})
		}, "both new filters enabled"},
		"a refused script that made a filter": {func(r []fakebackend.Run) {
			r[11].Stdout = svList([2]string{otherFilter, "1"}, [2]string{vacationID, "1"}, [2]string{expireID, "1"}, [2]string{offlineID("c3ludGgtZmlsdGVyLWItMDAwMS1hYmNkZWZn"), "1"})
		}, "made a filter"},
		"a script that Proton accepted": {func(r []fakebackend.Run) {
			r[10].Stderr, r[10].Exit, r[10].Stdout = "", 0, svResult("created", offlineID("c3ludGgtZmlsdGVyLWItMDAwMS1hYmNkZWZn"))
		}, "accepted the script it was to refuse"},
		"another error than 2001": {func(r []fakebackend.Run) {
			r[10].Stderr = "Error: [HTTP 422] 2024: Synthetic too long.\n"
		}, "not with the error 2001"},
		"a filter that is not disabled at the end": {func(r []fakebackend.Run) {
			r[len(r)-1].Stdout = svList([2]string{otherFilter, "1"}, [2]string{vacationID, "0"}, [2]string{expireID, "1"})
		}, "both filters disabled"},
		"a disable that reached one filter": {func(r []fakebackend.Run) {
			r[len(r)-2].Stdout = svResult("disabled", vacationID)
		}, "reached 1 filters, not the 2"},
		"an update that reached another filter": {func(r []fakebackend.Run) {
			r[7].Stdout = svResult("updated", expireID)
		}, "reached 1 filters"},
	} {
		runs := sieveRuns(t, b, sender, allWell)
		c.change(runs)
		_, out, _, err := runSieve(t, runs)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("%s: something was written: %v", name, statErr)
		}
	}
}

// The run is refused before anything runs when it is not given two accounts, and its
// options go with no other run.
func TestSieveRunNeedsTwoDifferentProfilesAndCombinesWithNothing(t *testing.T) {
	f := fakebackend.New(t)
	base := Config{Backend: f.Exe, Out: filepath.Join(t.TempDir(), "out"), Profile: "a", Sieve: true, Sender: "b"}
	for name, mutate := range map[string]func(c *Config){
		"no sender":         func(c *Config) { c.Sender = "" },
		"the same profile":  func(c *Config) { c.Sender = "a" },
		"a sender alone":    func(c *Config) { c.Sieve = false },
		"offline":           func(c *Config) { c.Offline, c.Profile = true, "" },
		"stage 2":           func(c *Config) { c.Stage2 = true },
		"stage 3":           func(c *Config) { c.Stage3 = true },
		"stage 4":           func(c *Config) { c.Stage4, c.Parent = true, "x" },
		"stage 5":           func(c *Config) { c.Stage5 = true },
		"stage 6":           func(c *Config) { c.Stage6, c.Parent = true, "x" },
		"a parent":          func(c *Config) { c.Parent = "x" },
		"a plus parent":     func(c *Config) { c.PlusParent = "x" },
		"a label":           func(c *Config) { c.Label = "x" },
		"a folder":          func(c *Config) { c.Folder = "x" },
		"no profile at all": func(c *Config) { c.Profile = "" },
	} {
		c := base
		mutate(&c)
		if err := Run(context.Background(), c); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("the backend ran: %v", calls)
	}
	// The command line says the same.
	for name, args := range map[string][]string{
		"no sender":        {"--sieve-filters", "a"},
		"the same profile": {"--sieve-filters", "--sender", "a", "a"},
		"a sender alone":   {"--sender", "b", "a"},
		"stage 5":          {"--sieve-filters", "--sender", "b", "--stage5", "a"},
		"stage 6":          {"--sieve-filters", "--sender", "b", "--stage6", "--parent", "x", "a"},
		"a label":          {"--sieve-filters", "--sender", "b", "--label", "x", "a"},
		"offline":          {"--sieve-filters", "--sender", "b", "--offline"},
	} {
		if code, _, errOut := cli(t, nil, args...); code != 2 || !strings.Contains(errOut, "usage:") {
			t.Errorf("%s: exit %d, stderr %q", name, code, errOut)
		}
	}
}

// Proton may put something before or after the subject a script gives the reply
// ("Auto: ..."): the run still sees the reply, and says that the subject is not the one
// of the changed script, which is only the evidence that the update took effect.
func TestSieveRunSeesAReplyWhoseSubjectProtonChanged(t *testing.T) {
	b, sender := sieveBuilders()
	runs := sieveRuns(t, b, sender, allWell)
	for i, r := range runs {
		if slices.Contains(r.Argv, "list") && strings.Contains(r.Stdout, sieveScript.reply) {
			runs[i].Stdout = strings.ReplaceAll(r.Stdout, sieveScript.reply, "Auto: "+subject+" (reply)")
		}
	}
	_, _, progress, err := runSieve(t, runs)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"the vacation reply is in Sent on the account: yes; the vacation reply is in the Inbox of the sender: yes",
		"(the update took effect): no\n"} {
		if !strings.Contains(progress, w) {
			t.Errorf("progress lacks %q: %q", w, progress)
		}
	}
	if strings.Contains(progress, "did NOT do all") {
		t.Errorf("progress: %q", progress)
	}
}
