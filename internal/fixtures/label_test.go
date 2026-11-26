package fixtures

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// The names below are synthetic. The first two hold every character a JSON
// encoder escapes, the next ones are shorter than the three bytes the scrubber
// learns from.
var labelNames = map[string]string{
	"special characters": `Q&A <x> "y" \z`,
	"escape lookalike":   `a&b`,
	"one byte":           "Q",
	"two bytes":          "Qz",
	"one special byte":   "&",
	"quote only":         `"`,
	"backslash only":     `\`,
}

// labelList is the list of labels as the backend prints it: encoded by Go's
// encoder, which writes & < > as & < >.
func labelList(t *testing.T, name string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"labels": []map[string]string{{"id": "L-synthetic-0001", "name": name, "color": "#112233"}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var labelListArgv = []string{"mail", "settings", "labels", "list", "--output=json"}

func labelRunArgv(name string) []string {
	return []string{"mail", "messages", "label", "--output=json", "--label=" + name, "--", "synth-message-id-0001"}
}

// noOriginal fails when the written set holds name, spelled plainly or as JSON
// writes it, in any file or in the manifest, or when it holds it as a whole
// argument value or listed placeholder (which is what a short name would look like).
func noOriginal(t *testing.T, dir, name string) {
	t.Helper()
	all := readAll(t, dir)
	enc, _ := json.Marshal(name)
	if len(name) >= minLearned {
		for _, form := range []string{name, string(enc[1 : len(enc)-1])} {
			if strings.Contains(all, form) {
				t.Errorf("the label name reached disk as %q", form)
			}
		}
	}
	var m Manifest
	if err := json.Unmarshal([]byte(manifestText(t, dir)), &m); err != nil {
		t.Fatal(err)
	}
	for _, e := range m.Entries {
		for _, a := range e.Argv {
			if strings.HasSuffix(a, name) && strings.HasPrefix(a, "--label=") {
				t.Errorf("the manifest holds the label name in %q", a)
			}
		}
	}
	for k, ps := range m.Placeholders {
		for _, p := range ps {
			if p == name {
				t.Errorf("the manifest lists the label name as a %s placeholder", k)
			}
		}
	}
}

func manifestText(t *testing.T, dir string) string {
	t.Helper()
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(s.m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func labelArg(t *testing.T, set *Set) string {
	t.Helper()
	for _, e := range set.Entries() {
		for _, a := range e {
			if strings.HasPrefix(a, "--label=") {
				return a
			}
		}
	}
	t.Fatal("no run with a --label argument")
	return ""
}

// A label name is replaced by its placeholder in the argument of the run that
// uses it, however it is spelled and however short it is, whether the list of
// labels was recorded before the run or after it, and the list and the argument
// get the same placeholder.
func TestALabelNameNeverReachesTheManifest(t *testing.T) {
	for what, name := range labelNames {
		for _, listFirst := range []bool{true, false} {
			t.Run(what, func(t *testing.T) {
				runs := []struct {
					argv   []string
					stdout string
				}{{labelListArgv, labelList(t, name)}, {labelRunArgv(name), `{"action":"label","count":1}`}}
				if !listFirst {
					runs[0], runs[1] = runs[1], runs[0]
				}
				r := NewRecorder()
				for _, run := range runs {
					if err := r.Record(run.argv, []byte(run.stdout), nil, 0); err != nil {
						t.Fatal(err)
					}
				}
				dir := writeSet(t, r)
				noOriginal(t, dir, name)
				set, err := Load(dir)
				if err != nil {
					t.Fatal(err)
				}
				arg := labelArg(t, set)
				if !strings.HasPrefix(arg, "--label=name-") {
					t.Fatalf("the argument is %q, want a name placeholder", arg)
				}
				list, ok := set.Lookup(labelListArgv)
				if !ok {
					t.Fatal("the list of labels is not in the set")
				}
				var l struct {
					Labels []struct{ Name string } `json:"labels"`
				}
				if err := json.Unmarshal(list.Stdout, &l); err != nil || len(l.Labels) != 1 {
					t.Fatalf("%v %s", err, list.Stdout)
				}
				if got := "--label=" + l.Labels[0].Name; got != arg {
					t.Errorf("one name, two placeholders: the list has %q, the argument %q", l.Labels[0].Name, arg)
				}
			})
		}
	}
}

// A name spelled with & < > \ in a JSON document and plainly in free text (an
// error message) is one value.
func TestADecodedLabelNameInFreeTextIsReplaced(t *testing.T) {
	name := `Q&A <x> \z`
	r := NewRecorder()
	if err := r.Record(labelListArgv, []byte(labelList(t, name)), nil, 0); err != nil {
		t.Fatal(err)
	}
	if err := r.Record([]string{"mail", "messages", "list", "--output=json"}, nil, []byte("Error: no label "+name+" on this profile\n"), 3); err != nil {
		t.Fatal(err)
	}
	dir := writeSet(t, r)
	noOriginal(t, dir, name)
	set, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, _ := set.Lookup([]string{"mail", "messages", "list", "--output=json"})
	if !bytes.Contains(res.Stderr, []byte("no label name-1 on")) {
		t.Errorf("stderr is %q: the name must be the placeholder of the list", res.Stderr)
	}
}

// Only the value of --label= is a label name: other flags and words of a run
// stay as they are, and a --label= without a value has nothing to replace.
func TestOnlyTheValueOfTheLabelFlagIsTheName(t *testing.T) {
	r := NewRecorder()
	argv := []string{"mail", "messages", "unlabel", "--output=json", "--label=", "--", "x"}
	if err := r.Record(argv, []byte(`{"action":"unlabel","count":0}`), nil, 0); err != nil {
		t.Fatal(err)
	}
	set, err := Load(writeSet(t, r))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(set.Entries()[0], " "); got != "mail messages unlabel --output=json --label= -- x" {
		t.Errorf("argv: %q", got)
	}
}
