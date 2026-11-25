package fixtures

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

// Everything below is synthetic: made-up identifiers, an invented person and
// reserved test domains. No mailbox produced any of it.
const (
	synthMsgID   = "c3ludGgtbWVzc2FnZS1pZC0wMDAxLWFiY2RlZg=="
	synthConvID  = "c3ludGgtY29udi1pZC0wMDAyLXh5end1dmc9PQ=="
	synthLabelID = "c3ludGgtbGFiZWwtaWQtMDAwMy1xcnN0dXY9PQ=="
	synthAttID   = "c3ludGgtYXR0YWNoLWlkLTAwMDQtbW5vcHE9PQ=="
	synthSubject = "Synthetic Invoice Reminder"
	synthSender  = "Carol Synthetic"
	synthMail    = "carol.synthetic@mail.synthetic.test"
	synthFile    = "synthetic-invoice-0042.pdf"
	synthProse   = "Dear Carol, the synthetic invoice 0042 is due on 2030-01-15.\nPlease pay quickly.\n"
	synthTok     = "synth-secret-value-0001"
)

var synthList = `{"messages":[{"id":"` + synthMsgID + `","conversation_id":"` + synthConvID + `","subject":"` + synthSubject +
	`","from_name":"` + synthSender + `","from_address":"` + synthMail + `","time":1893456000,"unread":1,"num_attachments":1,"labels":["0","5","` + synthLabelID +
	`"],"size":1234,"note_to_self":"a field nobody has seen before, with prose in it"}],"count":1,"total":1,"page":0,"page_size":25,"has_more":false}`

var synthGet = `{"id":"` + synthMsgID + `","subject":"` + synthSubject + `","from":{"Name":"` + synthSender + `","Address":"` + synthMail +
	`"},"to":[{"Name":"` + synthSender + `","Address":"` + synthMail + `"}],"cc":[],"bcc":[],"time":1893456000,"body":"<p>Dear Carol, pay 0042 at https://pay.synthetic.test/x?token=synth1234</p>",` +
	`"mime_type":"text/html","attachments":[{"id":"` + synthAttID + `","name":"` + synthFile + `","size":2048,"mime_type":"application/pdf","disposition":"attachment"}]}`

var synthStderr = "Error: message \"" + synthSubject + "\" not found (contact " + synthMail + ")\n"

var synthListArgv = []string{"mail", "messages", "list", "--output=json", "--profile=main", "--folder=inbox"}
var synthGetArgv = []string{"mail", "messages", "get", "--output=json", "--profile=main", "--config", "/tmp/volatile/config.yaml", "--dry-run=true", "--", synthMsgID}
var synthBodyArgv = []string{"mail", "messages", "get", "--output=text", "--render=text", "--body-only=true", "--dry-run=true", "--", synthMsgID}

// originals are the values that must never reach a file.
var originals = []string{synthMsgID, synthConvID, synthLabelID, synthAttID, synthSubject, synthSender, synthMail, "carol.synthetic", synthFile,
	"nobody has seen before", "pay.synthetic.test", "synth1234", "Dear Carol", "pay quickly", synthTok}

func record(t *testing.T) *Recorder {
	t.Helper()
	r := NewRecorder()
	for _, c := range []struct {
		argv           []string
		stdout, stderr string
		exit           int
	}{
		{synthListArgv, synthList, "", 0},
		{synthGetArgv, synthGet, "", 0},
		{synthBodyArgv, synthProse, "", 0},
		{[]string{"mail", "messages", "get", "--output=json", "--dry-run=true", "--", "missing"}, "", synthStderr, 3},
	} {
		if err := r.Record(c.argv, []byte(c.stdout), []byte(c.stderr), c.exit); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func writeSet(t *testing.T, r *Recorder) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "fixtures")
	if err := r.Write(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readNames(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func readAll(t *testing.T, dir string) string {
	t.Helper()
	var all strings.Builder
	for _, n := range readNames(t, dir) {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		all.Write(b)
	}
	return all.String()
}

func shapeOf(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsUpper(r):
			return 'A'
		case unicode.IsLower(r):
			return 'a'
		case unicode.IsDigit(r):
			return '0'
		}
		return r
	}, s)
}

// A placeholder is a counter of its kind. It must not depend on the value, so that
// nobody can compute the placeholder of a guessed value and compare.
func TestPlaceholdersAreCountersThatDoNotDependOnTheValue(t *testing.T) {
	a, b := NewRecorder().sc, NewRecorder().sc
	if p1, p2 := a.placeholder(KindID, synthMsgID), b.placeholder(KindID, synthAttID); p1 != "id-1" || p2 != "id-1" {
		t.Errorf("the first ID of a recording is %q and %q, not id-1 for both", p1, p2)
	}
	if again := a.placeholder(KindID, synthMsgID); again != "id-1" {
		t.Errorf("one value got two placeholders: %q", again)
	}
	if next := a.placeholder(KindID, synthAttID); next != "id-2" {
		t.Errorf("the second ID is %q", next)
	}
	if n := a.placeholder(KindName, synthSubject); n != "name-1" {
		t.Errorf("counters are per kind: %q", n)
	}
	for _, p := range []string{a.placeholder(KindID, "12345678"), a.placeholder(KindToken, synthTok)} {
		if !regexp.MustCompile(`^[a-z]+-[0-9]+$`).MatchString(p) {
			t.Errorf("a placeholder left the plain charset: %q", p)
		}
	}
	if e := a.placeholder(KindEmail, synthMail); e != "user-1@example.test" {
		t.Errorf("e-mail placeholder %q", e)
	}
	if u := a.placeholder(KindURL, "https://pay.synthetic.test/x?token=abc"); u != "https://example.test/url-1" {
		t.Errorf("URL placeholder %q", u)
	}
	if bd := a.placeholder(KindBody, "anything at all"); bd != SyntheticBody || a.placeholder(KindBody, "else") != SyntheticBody {
		t.Errorf("every body is the synthetic body: %q", bd)
	}
}

func TestRecordScrubsAMailboxAndKeepsOneValueOnePlaceholder(t *testing.T) {
	dir := writeSet(t, record(t))
	{
		all := readAll(t, dir)
		for _, o := range originals {
			if strings.Contains(all, o) {
				t.Errorf("an original value reached disk: %q", o)
			}
		}
	}
	set, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Entries()) != 4 {
		t.Fatalf("entries: %v", set.Entries())
	}
	// The runs are found by their scrubbed argv: the volatile flags are gone, the
	// message reference is its placeholder.
	byWord := map[string][]string{}
	for _, e := range set.Entries() {
		switch {
		case e[len(e)-1] == "missing":
			byWord["missing"] = e
		case e[2] == "get" && IsBodyOnly(e):
			byWord["body"] = e
		default:
			byWord[e[2]] = e
		}
	}
	listArgv, getArgv := byWord["list"], byWord["get"]
	if len(getArgv) == 0 || len(listArgv) == 0 {
		t.Fatalf("entries: %v", set.Entries())
	}
	want := []string{"mail", "messages", "get", "--output=json", "--dry-run=true", "--"}
	if strings.Join(getArgv[:6], " ") != strings.Join(want, " ") || len(getArgv) != 7 {
		t.Fatalf("the get argv is %q: the profile and the config path must be gone, the rest kept", getArgv)
	}
	list, _ := set.Lookup(listArgv)
	get, _ := set.Lookup(getArgv)
	if !json.Valid(list.Stdout) || !json.Valid(get.Stdout) {
		t.Fatalf("scrubbed stdout is not JSON: %s %s", list.Stdout, get.Stdout)
	}
	var l struct {
		Messages []map[string]any `json:"messages"`
		Count    float64          `json:"count"`
	}
	if err := json.Unmarshal(list.Stdout, &l); err != nil {
		t.Fatal(err)
	}
	m := l.Messages[0]
	if tm, _ := m["time"].(float64); tm <= ClockBase || tm >= ClockBase+ClockSpan || m["unread"] != float64(1) || l.Count != 1 || m["size"] != float64(SyntheticSize) {
		t.Errorf("the time and the size must be synthetic and the rest stay: %v", m)
	}
	labels := m["labels"].([]any)
	if labels[0] != "0" || labels[1] != "5" || labels[2] == synthLabelID || labels[2] != "id-3" {
		t.Errorf("system labels must stay and custom ones change: %v", labels)
	}
	if n := m["note_to_self"].(string); n == "" || strings.Contains(n, "nobody") {
		t.Errorf("a field the recorder has never seen was not scrubbed: %q", n)
	}
	// The message ID is the same placeholder in the list, in the get run's argv and in its JSON.
	id := m["id"].(string)
	var g map[string]any
	if err := json.Unmarshal(get.Stdout, &g); err != nil {
		t.Fatal(err)
	}
	if g["time"] != m["time"] {
		t.Errorf("one message, two times: list %v, get %v", m["time"], g["time"])
	}
	if g["id"] != id || id != "id-1" || getArgv[6] != id {
		t.Errorf("one value, three placeholders: list %q, get %v, argv %q", id, g["id"], getArgv[6])
	}
	atts := g["attachments"].([]any)[0].(map[string]any)
	if atts["mime_type"] != "application/pdf" || atts["disposition"] != "attachment" || g["mime_type"] != "text/html" || atts["size"] != float64(SyntheticSize) {
		t.Errorf("structure was changed: %v", atts)
	}
	if body := g["body"].(string); body != SyntheticBody {
		t.Errorf("body: %q", body)
	}
	from := g["from"].(map[string]any)
	if !strings.HasSuffix(from["Address"].(string), "@example.test") || from["Name"] == synthSender {
		t.Errorf("sender: %v", from)
	}
	if !strings.Contains(string(list.Stdout), from["Address"].(string)) {
		t.Errorf("the address has two placeholders")
	}
}

func TestTheArgvKeyDropsTheVolatileFlagsAndKeepsTheRest(t *testing.T) {
	got := Normalize([]string{"mail", "x", "--profile=a", "--config", "/x", "--limit=1", "--profile", "b", "--config=/y", "--dest-dir=/tmp/d", "--dest-dir", "/e", "--attach=/tmp/a", "--attach", "/b", "--", "--profile=c", "--attach=/c"})
	if strings.Join(got, " ") != "mail x --limit=1 -- --profile=c --attach=/c" {
		t.Errorf("Normalize = %q", got)
	}
}

func TestABodyIsReplacedWhole(t *testing.T) {
	r := NewRecorder()
	if err := r.Record(synthBodyArgv, []byte(synthProse), nil, 0); err != nil {
		t.Fatal(err)
	}
	dir := writeSet(t, r)
	set, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Entries()) != 1 {
		t.Fatalf("entries: %v", set.Entries())
	}
	res, ok := set.Lookup(set.Entries()[0])
	if !ok {
		t.Fatal("not found")
	}
	got := string(res.Stdout)
	if got != SyntheticBody {
		t.Errorf("the body is %q, not the synthetic body", got)
	}
	for _, word := range strings.Fields(synthProse) {
		if len(word) > 4 && strings.Contains(got, word) {
			t.Errorf("a word of the body survived: %q", word)
		}
	}
	if fs, err := LintSet(dir); err != nil || len(fs) != 0 {
		t.Fatalf("lint: %v %v", fs, err)
	}
	// Prose put back in place of the placeholder is a leak, though it has no shape of its own.
	for _, f := range readNames(t, dir) {
		if strings.HasSuffix(f, ".stdout") {
			if err := os.WriteFile(filepath.Join(dir, f), []byte(synthProse), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	fs, err := LintSet(dir)
	if err != nil || len(fs) != 1 || fs[0].Kind != KindName || !strings.HasSuffix(fs[0].File, ".stdout") {
		t.Fatalf("a bare body passed the lint: %v %v", fs, err)
	}
	// An empty body is an empty file, and lints clean.
	r = NewRecorder()
	if err := r.Record(synthBodyArgv, nil, nil, 0); err != nil {
		t.Fatal(err)
	}
	if fs, err := LintSet(writeSet(t, r)); err != nil || len(fs) != 0 {
		t.Fatalf("an empty body: %v %v", fs, err)
	}
	if IsBodyOnly(synthGetArgv) || !IsBodyOnly(synthBodyArgv) {
		t.Error("IsBodyOnly is wrong")
	}
}

func TestWriteIsDeterministicAndLeavesNothingElseBehind(t *testing.T) {
	d1, d2 := writeSet(t, record(t)), writeSet(t, record(t))
	n1, n2 := readNames(t, d1), readNames(t, d2)
	if strings.Join(n1, ",") != strings.Join(n2, ",") {
		t.Fatalf("file names differ: %v vs %v", n1, n2)
	}
	for _, n := range n1 {
		a, _ := os.ReadFile(filepath.Join(d1, n))
		b, _ := os.ReadFile(filepath.Join(d2, n))
		if string(a) != string(b) {
			t.Errorf("%s differs between two recordings", n)
		}
	}
	if !strings.Contains(strings.Join(n1, ","), "manifest.json") {
		t.Errorf("files = %v", n1)
	}
	leftovers := readNames(t, filepath.Dir(d1))
	if len(leftovers) != 1 || leftovers[0] != "fixtures" {
		t.Errorf("the parent directory holds %v", leftovers)
	}
	if err := record(t).Write(filepath.Join(t.TempDir(), "elsewhere")); err == nil {
		t.Error("a fixture set outside a directory named fixtures was written")
	}
}

func TestNothingUnscrubbedIsWrittenWhenTheScrubFails(t *testing.T) {
	// A bearer token is only recognised by its context; no word-level rule sees it.
	r := NewRecorder()
	err := r.Record([]string{"mail", "x"}, []byte("[]"), []byte("Authorization: Bearer abcdefgh12\n"), 2)
	if err == nil {
		t.Fatal("a context-only token was recorded")
	}
	if strings.Contains(err.Error(), "abcdefgh12") {
		t.Errorf("the error repeats the value: %v", err)
	}
	parent := t.TempDir()
	if err := r.Write(filepath.Join(parent, "fixtures")); err != nil {
		t.Fatal(err)
	}
	set, err := Load(filepath.Join(parent, "fixtures"))
	if err != nil || len(set.Entries()) != 0 {
		t.Fatalf("the refused record left an entry: %v %v", set, err)
	}

	// A defect between scrub and disk is caught by the check Write runs again.
	r = record(t)
	for k, e := range r.entries {
		e.stderr += "\nreach " + synthMail
		r.entries[k] = e
	}
	parent = t.TempDir()
	if err := r.Write(filepath.Join(parent, "fixtures")); err == nil {
		t.Fatal("Write accepted an unscrubbed e-mail")
	}
	if names := readNames(t, parent); len(names) != 0 {
		t.Errorf("Write left %v behind after refusing", names)
	}
}

func TestRecordRefusesWhatItCannotScrubSafely(t *testing.T) {
	r := NewRecorder()
	if err := r.Record(nil, nil, nil, 0); err == nil {
		t.Error("empty argv accepted")
	}
	if err := r.Record([]string{"x"}, []byte{0xff, 0xfe}, nil, 0); err == nil {
		t.Error("non-UTF-8 output accepted")
	}
}

func TestRecordingARunAgainReplacesTheEarlierOne(t *testing.T) {
	r := NewRecorder()
	for _, out := range []string{`{"id":"` + synthMsgID + `"}`, `{"id":"` + synthMsgID + `","count":2}`} {
		if err := r.Record(synthListArgv, []byte(out), nil, 0); err != nil {
			t.Fatal(err)
		}
	}
	set, err := Load(writeSet(t, r))
	if err != nil || len(set.Entries()) != 1 {
		t.Fatalf("%v %v", set, err)
	}
	res, _ := set.Lookup(synthListArgv)
	if !strings.Contains(string(res.Stdout), `"count":2`) {
		t.Errorf("the first run was kept: %s", res.Stdout)
	}
}

func TestLoadIsStrict(t *testing.T) {
	dir := writeSet(t, record(t))
	manifest := filepath.Join(dir, "manifest.json")
	orig, _ := os.ReadFile(manifest)
	cases := map[string]string{
		"unknown field":   strings.Replace(string(orig), `"schema": 1`, `"schema": 1, "extra": true`, 1),
		"wrong schema":    strings.Replace(string(orig), `"schema": 1`, `"schema": 2`, 1),
		"path in name":    regexp.MustCompile(`"stdout": "`).ReplaceAllString(string(orig), `"stdout": "../`),
		"not json":        "{",
		"missing outputs": strings.Replace(string(orig), `.stdout"`, `-gone.stdout"`, 1),
	}
	for name, content := range cases {
		if err := os.WriteFile(manifest, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(dir); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// The placeholder registry is trusted by the lint, so Load vets it.
	cases2 := map[string]string{
		"self-listed e-mail":      strings.Replace(string(orig), `"email": [`, `"email": [`+"\n      \"dave.real@lookalike.example.org\",", 1),
		"URL on a lookalike host": strings.Replace(string(orig), `"placeholders": {`, `"placeholders": {`+"\n    \"url\": [\"https://example.test.evil.org/x\"],", 1),
		"unknown kind":            strings.Replace(string(orig), `"placeholders": {`, `"placeholders": {`+"\n    \"secret\": [\"hunter2\"],", 1),
		"trailing data":           string(orig) + `{"schema": 1}`,
		"trailing garbage":        string(orig) + "x",
	}
	for name, content := range cases2 {
		if content == string(orig) {
			t.Fatalf("%s: the case did not change the manifest", name)
		}
		if err := os.WriteFile(manifest, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(dir); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if _, err := LintSet(dir); err == nil {
			t.Errorf("%s: the lint accepted it", name)
		}
	}
	if err := os.WriteFile(manifest, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	set, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := set.Lookup([]string{"mail", "nothing", "recorded"}); ok {
		t.Error("an argv nobody recorded was found")
	}
}

func TestLoadRefusesARepeatedArgvAndAnEmptyOne(t *testing.T) {
	dir := writeSet(t, record(t))
	manifest := filepath.Join(dir, "manifest.json")
	orig, _ := os.ReadFile(manifest)
	var m map[string]any
	if err := json.Unmarshal(orig, &m); err != nil {
		t.Fatal(err)
	}
	entries := m["entries"].([]any)
	for name, es := range map[string][]any{
		"repeated": append(entries, entries[0]),
		"empty":    append(entries, map[string]any{"argv": []any{}, "exit": 0}),
	} {
		m["entries"] = es
		b, _ := json.Marshal(m)
		if err := os.WriteFile(manifest, b, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(dir); err == nil {
			t.Errorf("%s argv accepted", name)
		}
	}
}

// A body with prose and an address, text or inside a JSON message, is replaced once
// and the result carries nothing that looks like an address.
func TestABodyWithAnAddressIsRecordedAndLeavesNoAddress(t *testing.T) {
	prose := "Hello Carol,\nplease write to carol.synthetic@mail.synthetic.test about invoice 0042.\nThanks\n"
	jsonGet := `{"id":"` + synthMsgID + `","body":"write to carol.synthetic@mail.synthetic.test or call","mime_type":"text/plain"}`
	r := NewRecorder()
	if err := r.Record(synthBodyArgv, []byte(prose), nil, 0); err != nil {
		t.Fatalf("a text body with an address: %v", err)
	}
	if err := r.Record(synthGetArgv, []byte(jsonGet), nil, 0); err != nil {
		t.Fatalf("a JSON body with an address: %v", err)
	}
	dir := writeSet(t, r)
	if fs, err := LintSet(dir); err != nil || len(fs) != 0 {
		t.Fatalf("lint: %v %v", fs, err)
	}
	for _, f := range readNames(t, dir) {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		if f != manifestName && strings.Contains(string(b), "@") {
			t.Errorf("%s holds an @: %q", f, b)
		}
	}
}

// A body of punctuation only is replaced like any other.
func TestAPunctuationOnlyBodyIsReplaced(t *testing.T) {
	r := NewRecorder()
	if err := r.Record(synthBodyArgv, []byte(":-)\n"), nil, 0); err != nil {
		t.Fatal(err)
	}
	dir := writeSet(t, r)
	set, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, _ := set.Lookup(set.Entries()[0])
	if string(res.Stdout) != SyntheticBody {
		t.Errorf("the body is %q", res.Stdout)
	}
}

// A body equal to a subject (in either order) is still the synthetic body, and the
// subject is still a name.
func TestABodyEqualToASubjectIsStillTheSyntheticBody(t *testing.T) {
	for _, doc := range []string{
		`{"subject":"Meeting tomorrow","body":"Meeting tomorrow"}`,
		`{"body":"Meeting tomorrow","subject":"Meeting tomorrow"}`,
	} {
		r := NewRecorder()
		if err := r.Record(synthGetArgv, []byte(doc), nil, 0); err != nil {
			t.Fatal(err)
		}
		dir := writeSet(t, r)
		set, err := Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		res, _ := set.Lookup(set.Entries()[0])
		var g map[string]string
		if err := json.Unmarshal(res.Stdout, &g); err != nil {
			t.Fatal(err)
		}
		if g["body"] != SyntheticBody || g["subject"] != "name-1" {
			t.Errorf("%s -> %v", doc, g)
		}
		if fs, err := LintSet(dir); err != nil || len(fs) != 0 {
			t.Fatalf("lint: %v %v", fs, err)
		}
	}
}
