package fixtures

import (
	"strings"
	"testing"
)

// Synthetic: a script a person wrote, as the backend prints it back, with a
// line break, quotes, a text: block, a token that only the run's message has, an
// address to redirect to and a short word that only a flag can mark.
const (
	sieveNonce  = "0a1b2c3d4e5f"
	sieveToken  = "fixturerecord " + sieveNonce
	sieveName   = "Synthetic sieve filter of a run"
	sieveRedir  = "synthetic.person@mail.synthetic.test"
	sieveSecret = `require [\"vacation\",\"fileinto\"];\nif header :contains \"subject\" \"` + sieveToken + `\" {\n  vacation :days 1 :subject \"` + sieveToken + ` auto-reply\" text:\nSynthetic reply for ` + sieveRedir + `\n.\n;\n  redirect \"` + sieveRedir + `\";\n}\n`
)

var (
	sieveCreate = []string{"mail", "settings", "filters", "create", "--output=json", "--quiet=true", "--no-input=true", "--no-log=true", "--name=" + sieveName, "--sieve=-"}
	sieveUpdate = []string{"mail", "settings", "filters", "update", "--output=json", "--quiet=true", "--no-input=true", "--no-log=true", "--name=" + sieveName + ", changed", "--sieve=-", "--", filterIDOne}
	sieveGet    = []string{"mail", "settings", "filters", "get", "--output=json", "--quiet=true", "--", filterIDOne}
	sieveRefuse = []string{"mail", "settings", "filters", "create", "--output=json", "--quiet=true", "--name=" + sieveName + " invalid", "--sieve=-"}
	sieveSend   = []string{"mail", "messages", "send", "--output=json", "--quiet=true", "--to=" + sieveRedir, "--subject=" + sieveToken, "--body=-"}
	sieveSearch = []string{"mail", "messages", "list", "--output=json", "--quiet=true", "--folder=all", "--keyword=" + sieveToken, "--limit=5"}
	sieveMsg    = []string{"mail", "messages", "get", "--output=json", "--quiet=true", "--dry-run=true", "--", filterIDTwo}
)

const (
	sieveGetJSON    = `{"id":"` + filterIDOne + `","name":"` + sieveName + `","status":1,"version":2,"sieve":"` + sieveSecret + `"}`
	sieveSearchJSON = `{"count":1,"has_more":false,"messages":[{"id":"` + filterIDTwo + `","conversation_id":"` + filterIDOne + `","subject":"` + sieveToken + ` auto-reply","from_name":"` + sieveRedir + `","from_address":"` + sieveRedir + `","time":1893456000,"unread":1,"num_attachments":0,"labels":["0","5"],"size":2048}],"page":0,"page_size":5,"total":1}`
	sieveMsgJSON    = `{"id":"` + filterIDTwo + `","subject":"` + sieveToken + `","expires":1893459999,"body":"Synthetic body of ` + sieveRedir + `","mime_type":"text/plain"}`
	// What Proton says of a script it refuses, in the language of the account.
	sieveRefusal = "Error: [HTTP 400] 2001: Reprezentacja filtra jest nieprawidłowa.\n"
)

func recordSieve(t *testing.T) (string, *Set) {
	t.Helper()
	r := NewRecorder()
	for _, run := range []struct {
		argv           []string
		stdout, stderr string
		exit           int
	}{
		{sieveCreate, `{"action":"created","count":1,"dry_run":false,"ids":["` + filterIDOne + `"],"kind":"filter","name":"` + sieveName + `"}`, "", 0},
		{sieveGet, sieveGetJSON, "", 0},
		{sieveUpdate, `{"action":"updated","count":1,"dry_run":false,"ids":["` + filterIDOne + `"],"kind":"filter","name":"` + sieveName + `, changed"}`, "", 0},
		{sieveRefuse, "", sieveRefusal, 1},
		// The send comes first of the runs that carry the bare token, as in a recording
		// run: its result teaches the scrubber the token, which every later run holds.
		{sieveSend, `{"action":"sent","count":1,"dry_run":false,"ids":["` + filterIDTwo + `"],"kind":"message","name":"` + sieveToken + `"}`, "", 0},
		{sieveSearch, sieveSearchJSON, "", 0},
		{sieveMsg, sieveMsgJSON, "", 0},
	} {
		if err := r.Record(run.argv, []byte(run.stdout), []byte(run.stderr), run.exit); err != nil {
			t.Fatal(err)
		}
	}
	dir := writeSet(t, r)
	findings, err := LintSet(dir)
	if err != nil || len(findings) != 0 {
		t.Fatalf("the lint of the set: %v %v", findings, err)
	}
	set, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, set
}

// The name of a filter, its script, the token, the address a script redirects to and
// the ids, all of them given as arguments or read back from the backend, are
// placeholders on disk; what is public stays: --sieve=- (the script is on standard
// input and never in an argument), the error code of a refusal and the system labels.
func TestAFilterMadeFromAScriptLeavesNothingOfTheScriptOnDisk(t *testing.T) {
	dir, set := recordSieve(t)
	all := readAll(t, dir) + manifestText(t, dir)
	originals := []string{sieveName, sieveToken, sieveNonce, sieveRedir, filterIDOne, filterIDTwo}
	originals = append(originals, "vacation", "fileinto", "redirect", "auto-reply", "text:")
	for _, v := range originals {
		if strings.Contains(all, v) {
			t.Errorf("%q reached disk", v)
		}
	}
	for _, e := range set.Entries() {
		if !strings.Contains(strings.Join(e, " "), "--sieve=-") && (strings.Contains(strings.Join(e, " "), "filters create") || strings.Contains(strings.Join(e, " "), "filters update")) {
			t.Errorf("the flag --sieve=- was lost: %q", e)
		}
	}
	var refusal, search string
	for _, e := range set.Entries() {
		res, _ := set.Lookup(e)
		if res.Exit == 1 {
			refusal = string(res.Stderr)
		}
		if strings.Contains(strings.Join(e, " "), "messages list") {
			search = string(res.Stdout)
		}
	}
	if !strings.Contains(refusal, "[HTTP 400] 2001") {
		t.Errorf("the refusal lost its code: %q", refusal)
	}
	if !strings.Contains(search, `"0"`) || !strings.Contains(search, `"5"`) {
		t.Errorf("the system labels of the message were scrubbed: %s", search)
	}
}

// A script is one value, whatever is in it: the read of a filter has its script
// replaced as a whole, and the script is never learned apart from its words, so
// "vacation" stays usable as an ordinary word elsewhere.
func TestTheScriptOfAReadBackFilterIsOnePlaceholder(t *testing.T) {
	_, set := recordSieve(t)
	var get Result
	for _, e := range set.Entries() {
		if strings.Contains(strings.Join(e, " "), "filters get") {
			get, _ = set.Lookup(e)
		}
	}
	s := string(get.Stdout)
	if !strings.Contains(s, `"sieve": "name-`) && !strings.Contains(s, `"sieve":"name-`) {
		t.Errorf("the script of the filter is not a placeholder: %s", s)
	}
	if strings.Count(s, "\n") > 1 && strings.Contains(s, `\n`) {
		t.Errorf("a line break of the script reached the output: %s", s)
	}
}

// A script that the recorder did not scrub is found by the lint: the address in it,
// and the token.
func TestTheLintFindsAnUnscrubbedScript(t *testing.T) {
	if got := check("x", `{"sieve":"redirect \"`+sieveRedir+`\";"}`, modeJSON, nil); len(got) == 0 {
		t.Error("a script with an address passed the lint")
	}
	if got := check("x", `{"sieve":"x"}`, modeJSON, nil); len(got) == 0 {
		t.Error("a script as a plain value passed the lint")
	}
}
