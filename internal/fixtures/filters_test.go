package fixtures

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// Synthetic values of a filter run. The short ones are shorter than the three bytes
// the scrubber learns from, so only the flag that carries them can mark them.
const (
	filterName   = "Synthetic filter of a run"
	filterValue  = "synthetic-token 0a1b2c"
	shortValue   = "Zq"
	folderName   = "Synthetic Folder"
	shortFolder  = "Fz"
	labelName    = "Synthetic Label"
	filterIDOne  = "c3ludGgtZmlsdGVyLTAwMDEtYWJjZGVmZ2hpamtsbW5vcHFyc3R1dnd4eXo="
	filterIDTwo  = "c3ludGgtZmlsdGVyLTAwMDItYWJjZGVmZ2hpamtsbW5vcHFyc3R1dnd4eXo="
	filterScript = `require [\"fileinto\"];\n# synthetic\nif header :contains \"Subject\" \"` + filterValue + `\" { fileinto \"` + folderName + `\"; }`
)

var filtersArgv = struct{ list, get, create, createShort, system []string }{
	list: []string{"mail", "settings", "filters", "list", "--output=json", "--quiet=true"},
	get:  []string{"mail", "settings", "filters", "get", "--output=json", "--quiet=true", "--", filterIDOne},
	create: []string{"mail", "settings", "filters", "create", "--output=json", "--quiet=true", "--name=" + filterName, "--match=all",
		"--if=subject not contains " + filterValue, "--into=" + folderName, "--label=" + labelName, "--mark-read=true"},
	createShort: []string{"mail", "settings", "filters", "create", "--output=json", "--quiet=true", "--name=Nm", "--match=any",
		"--if=sender is " + shortValue, "--if=attachments contains", "--into=" + shortFolder, "--star=true"},
	system: []string{"mail", "settings", "filters", "create", "--output=json", "--quiet=true", "--name=Nm2", "--match=all", "--if=sender is " + shortValue, "--into=Archive"},
}

const (
	filterListJSON   = `{"count":2,"filters":[{"id":"` + filterIDOne + `","name":"` + filterName + `","status":1,"version":2},{"id":"` + filterIDTwo + `","name":"Nm","status":0,"version":2}]}`
	filterGetJSON    = `{"id":"` + filterIDOne + `","name":"` + filterName + `","status":1,"version":2,"sieve":"` + filterScript + `","rule":{"conditions":[{"field":"subject","comparator":"contains","value":"` + filterValue + `","negate":true},{"field":"attachments","comparator":"contains"}],"match_any":false,"labels":["` + folderName + `","` + labelName + `"],"mark_read":true}}`
	filterCreateJSON = `{"action":"created","count":1,"dry_run":false,"ids":["` + filterIDOne + `"],"kind":"filter","name":"` + filterName + `"}`
)

func recordFilters(t *testing.T) (string, *Set) {
	t.Helper()
	r := NewRecorder()
	for _, run := range []struct {
		argv   []string
		stdout string
	}{
		{filtersArgv.list, filterListJSON}, {filtersArgv.create, filterCreateJSON}, {filtersArgv.get, filterGetJSON},
		{filtersArgv.createShort, `{"action":"created","count":1,"dry_run":false,"ids":["` + filterIDTwo + `"],"kind":"filter","name":"Nm"}`},
		{filtersArgv.system, `{"action":"created","count":1,"dry_run":false,"ids":["` + filterIDTwo + `"],"kind":"filter","name":"Nm2"}`},
	} {
		if err := r.Record(run.argv, []byte(run.stdout), nil, 0); err != nil {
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

// The name of a filter, the value of a condition, a folder and a label, all of
// them given as arguments and read back from the backend, are placeholders in the
// manifest and in every file, whether they are short or long; the words of the
// condition and Proton's own words stay.
func TestAFilterRunLeavesNoNameValueFolderOrLabelOnDisk(t *testing.T) {
	dir, set := recordFilters(t)
	all := readAll(t, dir) + manifestText(t, dir)
	for _, v := range []string{filterName, filterValue, folderName, labelName, filterIDOne, filterIDTwo} {
		if strings.Contains(all, v) {
			t.Errorf("%q reached disk", v)
		}
	}
	// The short values only the flags and the keys can mark.
	for _, a := range allArgs(set) {
		for _, bad := range []string{"--name=Nm", "--if=sender is Zq", "--into=Fz", "=Nm2"} {
			if strings.Contains(a, bad) {
				t.Errorf("%q in the argument %q", bad, a)
			}
		}
	}
}

func allArgs(set *Set) []string {
	var out []string
	for _, e := range set.Entries() {
		out = append(out, strings.Join(e, "\x00"))
	}
	return out
}

func TestTheWordsOfAConditionAndTheSystemFoldersStay(t *testing.T) {
	_, set := recordFilters(t)
	var created, system []string
	for _, e := range set.Entries() {
		for _, a := range e {
			switch {
			case strings.HasPrefix(a, "--if=subject not contains "):
				created = append(created, a)
			case strings.HasPrefix(a, "--if=sender is "):
				system = append(system, a)
			case a == "--if=attachments contains", a == "--into=Archive", a == "--match=all", a == "--mark-read=true", a == "--star=true":
				system = append(system, a)
			}
		}
	}
	if len(created) != 1 || !strings.HasPrefix(created[0], "--if=subject not contains name-") {
		t.Errorf("the negated condition: %q", created)
	}
	for _, want := range []string{"--if=attachments contains", "--into=Archive", "--match=all", "--mark-read=true", "--star=true"} {
		found := false
		for _, a := range system {
			found = found || a == want
		}
		if !found {
			t.Errorf("%q was changed or lost: %q", want, system)
		}
	}
	for _, a := range system {
		if strings.HasPrefix(a, "--if=sender is ") && !strings.HasPrefix(a, "--if=sender is name-") {
			t.Errorf("the short value of a condition is not a placeholder: %q", a)
		}
	}
}

func TestTheFieldAndTheComparatorOfAReadBackFilterAreKept(t *testing.T) {
	_, set := recordFilters(t)
	var getArgv []string
	for _, e := range set.Entries() {
		if slices.Contains(e, "get") {
			getArgv = e
		}
	}
	got, ok := set.Lookup(getArgv)
	if !ok {
		t.Fatal("the read of the filter is not in the set")
	}
	var f struct {
		ID, Name string
		Status   int
		Version  int
		Sieve    string
		Rule     struct {
			Conditions []struct {
				Field, Comparator, Value string
				Negate                   bool
			}
			MatchAny bool     `json:"match_any"`
			Labels   []string `json:"labels"`
			MarkRead bool     `json:"mark_read"`
		}
	}
	if err := json.Unmarshal(got.Stdout, &f); err != nil {
		t.Fatalf("%v: %s", err, got.Stdout)
	}
	c := f.Rule.Conditions
	if len(c) != 2 || c[0].Field != "subject" || c[0].Comparator != "contains" || !c[0].Negate || c[1].Field != "attachments" || c[1].Comparator != "contains" || c[1].Value != "" {
		t.Errorf("the conditions: %+v", c)
	}
	if !strings.HasPrefix(c[0].Value, "name-") || !strings.HasPrefix(f.Name, "name-") || f.Status != 1 || f.Version != 2 || !f.Rule.MarkRead || f.Rule.MatchAny {
		t.Errorf("the filter: %+v", f)
	}
	if len(f.Rule.Labels) != 2 || f.Sieve == "" || strings.Contains(f.Sieve, "fileinto \"Synthetic") {
		t.Errorf("the folder and the label, and the script: %+v", f)
	}
	// One value, one placeholder: the value of the condition is the same in the
	// argument that made it and in what was read back.
	for _, e := range set.Entries() {
		for _, a := range e {
			if strings.HasPrefix(a, "--if=subject not contains ") && !strings.HasSuffix(a, " "+c[0].Value) {
				t.Errorf("the argument %q and the read value %q are not one placeholder", a, c[0].Value)
			}
		}
	}
}

func TestANumberOfAFilterListThatIsNotKnownStopsTheRecording(t *testing.T) {
	r := NewRecorder()
	err := r.Record(filtersArgv.list, []byte(`{"count":1,"filters":[{"id":"`+filterIDOne+`","name":"x y z","status":1,"version":2,"priority":7}]}`), nil, 0)
	if err == nil || !strings.Contains(err.Error(), "priority") {
		t.Errorf("an unknown number: %v", err)
	}
}

// A folder or a label of one or two characters, read back under "labels" of a
// rule, is a name and not one of Proton's system ids ("0", "5", "15"): it is a
// placeholder, and the lint refuses it when it is not.
func TestAShortFolderOrLabelNameInTheLabelsOfARuleIsScrubbedAndLinted(t *testing.T) {
	get := `{"id":"` + filterIDOne + `","name":"Nm","status":1,"version":2,"rule":{"conditions":[{"field":"subject","comparator":"contains","value":"zz"}],"labels":["Fz","Lb","15"]}}`
	r := NewRecorder()
	if err := r.Record(filtersArgv.get, []byte(get), nil, 0); err != nil {
		t.Fatal(err)
	}
	dir := writeSet(t, r)
	for _, o := range []string{`"Fz"`, `"Lb"`} {
		if strings.Contains(readAll(t, dir), o) {
			t.Errorf("%s reached disk", o)
		}
	}
	if !strings.Contains(readAll(t, dir), `"15"`) {
		t.Error("a system id was replaced")
	}
	// What a recorder that did not scrub would write is found by the lint.
	if got := check("x", `{"rule":{"labels":["Fz","15"]}}`, modeJSON, nil); len(got) != 1 || got[0].Kind != KindID || got[0].Len != 2 {
		t.Errorf("the lint found %v", got)
	}
}
