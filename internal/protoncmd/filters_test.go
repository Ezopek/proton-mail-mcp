package protoncmd

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// stageFive builds one argument list per filter command, with awkward values where
// a value is accepted.
func stageFive(t *testing.T, b Builder) map[Name][]string {
	t.Helper()
	build := func(argv []string, err error) []string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return argv
	}
	return map[Name][]string{
		FiltersList: b.FiltersList(),
		FiltersGet:  build(b.FilterGet(id1)),
		FiltersCreate: build(b.FilterCreate(FilterSpec{
			Name: "Receipts", Match: MatchAny,
			Conditions: []FilterCondition{
				{Field: FieldSubject, Comparator: Contains, Value: "invoice"},
				{Field: FieldSender, Not: true, Comparator: Is, Value: "a@example.test"},
				{Field: FieldAttachments, Comparator: Contains},
			},
			Into: "Archive", Labels: []string{"Accounting", "Tax"}, MarkRead: true, Star: true,
		})),
		FiltersUpdate: build(b.FilterUpdate(id1, FilterSpec{
			Name:       "Receipts 2",
			Conditions: []FilterCondition{{Field: FieldRecipient, Comparator: Ends, Value: "@example.test"}},
			Labels:     []string{"Accounting"},
		})),
		FiltersEnable:  build(b.FilterEnable(id1, id2)),
		FiltersDisable: build(b.FilterDisable(id1, id2)),
		FiltersReorder: build(b.FilterReorder(id2, id1)),
		FiltersApply:   build(b.FilterApply(id1)),
	}
}

func TestTheFiltersOfOneFilterAreBuiltFromAStructuredRule(t *testing.T) {
	b := Builder{Profile: "test-profile"}
	rule := FilterSpec{
		Name:       "A filter",
		Conditions: []FilterCondition{{Field: FieldSubject, Comparator: Starts, Value: "fixturerecord 0123"}},
		Into:       "Folder One",
		Labels:     []string{"Label One"},
	}
	create, err := b.FilterCreate(rule)
	if err != nil {
		t.Fatal(err)
	}
	// The match is always spelled out, and the actions that are not asked for are not there.
	wantCreate := withApp("settings", "filters create", "--name=A filter", "--match=all", "--if=subject starts fixturerecord 0123", "--into=Folder One", "--label=Label One")
	if !slices.Equal(create, wantCreate) {
		t.Errorf("create:\n got %q\nwant %q", create, wantCreate)
	}
	// A rename keeps the rule: it has no condition and no action.
	rename, err := b.FilterRename(id1, "New name")
	if err != nil {
		t.Fatal(err)
	}
	if want := withApp("settings", "filters update", "--name=New name", "--", id1); !slices.Equal(rename, want) {
		t.Errorf("rename:\n got %q\nwant %q", rename, want)
	}
	// An update with no name keeps the name.
	rule.Name = ""
	update, err := b.FilterUpdate(id1, rule)
	if err != nil {
		t.Fatal(err)
	}
	if want := withApp("settings", "filters update", "--match=all", "--if=subject starts fixturerecord 0123", "--into=Folder One", "--label=Label One", "--", id1); !slices.Equal(update, want) {
		t.Errorf("update:\n got %q\nwant %q", update, want)
	}
}

// Every value of a filter is one argument after its own flag, and the one place a
// condition's words are joined is the --if argument, whose first words are fixed.
func TestFilterValuesThatLookLikeFlagsOrConditionsStayValues(t *testing.T) {
	hostile := []string{"--yes", "-y", "--sieve=x", "--all", "--", "-", "--into=trash", "not contains x", "contains", "subject contains y", "x --if=y", "=", "a,b", "\"q\""}
	allowed := []string{"--output", "--quiet", "--no-input", "--no-log", "--profile", "--name", "--match", "--if", "--into", "--label", "--mark-read", "--star"}
	b := Builder{Profile: "p"}
	n := 0
	for _, h := range hostile {
		spec := FilterSpec{
			Name:       h,
			Conditions: []FilterCondition{{Field: FieldSubject, Comparator: Contains, Value: h}, {Field: FieldSender, Not: true, Comparator: Matches, Value: h}},
			Into:       h, Labels: []string{h, h},
		}
		for name, build := range map[string]func() ([]string, error){
			"create": func() ([]string, error) { return b.FilterCreate(spec) },
			"update": func() ([]string, error) { return b.FilterUpdate(id1, spec) },
			"rename": func() ([]string, error) { return b.FilterRename(id1, h) },
		} {
			argv, err := build()
			if err != nil {
				t.Fatalf("%s %q: %v", name, h, err)
			}
			n++
			words := 4
			end := len(argv)
			if sep := slices.Index(argv, "--"); sep >= 0 {
				end = sep
				if !slices.Equal(argv[sep+1:], []string{id1}) {
					t.Errorf("%s %q: after the separator %q", name, h, argv[sep+1:])
				}
			}
			for _, a := range argv[words:end] {
				flag, _, ok := strings.Cut(a, "=")
				if !ok || !slices.Contains(allowed, flag) {
					t.Errorf("%s %q: %q is not an allowed flag with a value: %q", name, h, a, argv)
				}
			}
		}
	}
	if n != len(hostile)*3 {
		t.Errorf("%d argument lists were checked", n)
	}
	argv, _ := b.FilterCreate(FilterSpec{Name: "n", Conditions: []FilterCondition{{Field: FieldSubject, Comparator: Contains, Value: "subject contains y"}}, MarkRead: true})
	if !slices.Contains(argv, "--if=subject contains subject contains y") {
		t.Errorf("a value with the words of a condition is still the value of one: %q", argv)
	}
}

func TestAFilterRuleThatTheBackendWouldReadDifferentlyIsRefused(t *testing.T) {
	b := Builder{}
	ok := FilterSpec{Name: "n", Conditions: []FilterCondition{{Field: FieldSubject, Comparator: Contains, Value: "x"}}, MarkRead: true}
	with := func(f func(*FilterSpec)) FilterSpec {
		s := ok
		s.Conditions = slices.Clone(ok.Conditions)
		f(&s)
		return s
	}
	cond := func(c FilterCondition) FilterSpec {
		return with(func(s *FilterSpec) { s.Conditions = []FilterCondition{c} })
	}
	for name, c := range map[string]struct {
		spec FilterSpec
		want error
	}{
		"no name":                       {with(func(s *FilterSpec) { s.Name = "" }), ErrEmpty},
		"no condition":                  {with(func(s *FilterSpec) { s.Conditions = nil }), ErrFilterRule},
		"no action":                     {with(func(s *FilterSpec) { s.MarkRead = false }), ErrFilterRule},
		"an unknown match":              {with(func(s *FilterSpec) { s.Match = "some" }), ErrFilterRule},
		"an unknown field":              {cond(FilterCondition{Field: "body", Comparator: Contains, Value: "x"}), ErrFilterRule},
		"an empty field":                {cond(FilterCondition{Comparator: Contains, Value: "x"}), ErrFilterRule},
		"an unknown comparator":         {cond(FilterCondition{Field: FieldSubject, Comparator: "not", Value: "x"}), ErrFilterRule},
		"an empty comparator":           {cond(FilterCondition{Field: FieldSubject, Value: "x"}), ErrFilterRule},
		"a comparator with a word":      {cond(FilterCondition{Field: FieldSubject, Comparator: "contains x", Value: "y"}), ErrFilterRule},
		"a field with a word":           {cond(FilterCondition{Field: "subject contains", Comparator: Contains, Value: "y"}), ErrFilterRule},
		"no value":                      {cond(FilterCondition{Field: FieldSubject, Comparator: Contains}), ErrFilterRule},
		"a value with a line break":     {cond(FilterCondition{Field: FieldSubject, Comparator: Contains, Value: "a\nb"}), ErrFilterRule},
		"a value with a return":         {cond(FilterCondition{Field: FieldSubject, Comparator: Contains, Value: "a\rb"}), ErrFilterRule},
		"a value with a tab":            {cond(FilterCondition{Field: FieldSubject, Comparator: Contains, Value: "a\tb"}), ErrFilterRule},
		"a value with a NUL":            {cond(FilterCondition{Field: FieldSubject, Comparator: Contains, Value: "a\x00b"}), ErrFilterRule},
		"a value with a leading space":  {cond(FilterCondition{Field: FieldSubject, Comparator: Contains, Value: " x"}), ErrFilterRule},
		"a value with a trailing space": {cond(FilterCondition{Field: FieldSubject, Comparator: Contains, Value: "x "}), ErrFilterRule},
		"a value of spaces":             {cond(FilterCondition{Field: FieldSubject, Comparator: Contains, Value: "  "}), ErrFilterRule},
		"an attachments value":          {cond(FilterCondition{Field: FieldAttachments, Comparator: Contains, Value: "x"}), ErrFilterRule},
		"an attachments comparator":     {cond(FilterCondition{Field: FieldAttachments, Comparator: Is}), ErrFilterRule},
		"a name with a line break":      {with(func(s *FilterSpec) { s.Name = "a\nb" }), ErrFilterRule},
		"a folder with a line break":    {with(func(s *FilterSpec) { s.Into = "a\nb" }), ErrFilterRule},
		"an empty label":                {with(func(s *FilterSpec) { s.Labels = []string{""} }), ErrEmpty},
		"a label with a line break":     {with(func(s *FilterSpec) { s.Labels = []string{"a\nb"} }), ErrFilterRule},
	} {
		for what, build := range map[string]func() ([]string, error){
			"create": func() ([]string, error) { return b.FilterCreate(c.spec) },
			"update": func() ([]string, error) { return b.FilterUpdate(id1, c.spec) },
		} {
			if what == "update" && name == "no name" {
				continue // an update with no name keeps it
			}
			if argv, err := build(); !errors.Is(err, c.want) || argv != nil {
				t.Errorf("%s, %s: %q, %v", what, name, argv, err)
			}
		}
	}
	for name, build := range map[string]func() ([]string, error){
		"rename to nothing":      func() ([]string, error) { return b.FilterRename(id1, "") },
		"rename to a line break": func() ([]string, error) { return b.FilterRename(id1, "a\nb") },
	} {
		if argv, err := build(); err == nil || argv != nil {
			t.Errorf("%s: %q, %v", name, argv, err)
		}
	}
}

// A filter that is not named by a full id could be a name, or a short id the backend
// completes from a cache, and so be any filter of the account: the commands refuse it.
func TestFilterCommandsTakeFullIdsAndNothingElse(t *testing.T) {
	b := Builder{}
	good := FilterSpec{Name: "n", Conditions: []FilterCondition{{Field: FieldSubject, Comparator: Contains, Value: "x"}}, MarkRead: true}
	for name, build := range map[string]func(ref string) ([]string, error){
		"get":     func(r string) ([]string, error) { return b.FilterGet(r) },
		"update":  func(r string) ([]string, error) { return b.FilterUpdate(r, good) },
		"rename":  func(r string) ([]string, error) { return b.FilterRename(r, "n") },
		"enable":  func(r string) ([]string, error) { return b.FilterEnable(id1, r) },
		"disable": func(r string) ([]string, error) { return b.FilterDisable(r) },
		"reorder": func(r string) ([]string, error) { return b.FilterReorder(r, id1) },
		"apply":   func(r string) ([]string, error) { return b.FilterApply(r) },
	} {
		for ref, want := range map[string]error{"": ErrEmpty, "Receipts": ErrNotID, "abc12345": ErrNotID, "--all": ErrNotID} {
			if argv, err := build(ref); !errors.Is(err, want) || argv != nil {
				t.Errorf("%s %q: %q, %v", name, ref, argv, err)
			}
		}
	}
	// Apply with no filter would run every enabled filter; there is no way to ask for it.
	for name, build := range map[string]func() ([]string, error){
		"apply":   func() ([]string, error) { return b.FilterApply() },
		"enable":  func() ([]string, error) { return b.FilterEnable() },
		"disable": func() ([]string, error) { return b.FilterDisable() },
		"reorder": func() ([]string, error) { return b.FilterReorder() },
	} {
		if argv, err := build(); !errors.Is(err, ErrEmpty) || argv != nil {
			t.Errorf("%s with no id: %q, %v", name, argv, err)
		}
	}
}

// An update always carries a whole rule or only a name, so the two traps of the
// backend (actions given with no condition are dropped without a word; a condition
// given alone clears the actions) cannot be built.
func TestAnUpdateIsAWholeRuleOrARenameAndNothingInBetween(t *testing.T) {
	b := Builder{}
	for name, spec := range map[string]FilterSpec{
		"actions with no condition":  {Name: "n", Into: "Archive", MarkRead: true},
		"a name alone":               {Name: "n"},
		"a match alone":              {Match: MatchAny},
		"a condition with no action": {Conditions: []FilterCondition{{Field: FieldSubject, Comparator: Contains, Value: "x"}}},
	} {
		if argv, err := b.FilterUpdate(id1, spec); !errors.Is(err, ErrFilterRule) || argv != nil {
			t.Errorf("%s: %q, %v", name, argv, err)
		}
	}
}

// stageSieve builds the argument list of each of the two builders of a script.
func stageSieve(t *testing.T, b Builder) map[Name][]string {
	t.Helper()
	create, err := b.FilterCreateSieve("Reply", "require [\"vacation\"];\n")
	if err != nil {
		t.Fatal(err)
	}
	update, err := b.FilterUpdateSieve(id1, "keep;\n", "Reply 2")
	if err != nil {
		t.Fatal(err)
	}
	return map[Name][]string{FiltersCreateSieve: create.Argv, FiltersUpdateSieve: update.Argv}
}

// scriptBuilders are the only methods of a Builder that take a script.
var scriptBuilders = []string{"FilterCreateSieve", "FilterUpdateSieve"}

// There is no way to delete a filter and none to give the backend a script except
// the two builders made for it: no path, no other builder, no field of a rule and no
// argument list of any builder says either, and no builder makes a filter that is
// not enabled.
func TestThereIsNoFilterDeleteAndOnlyTwoBuildersTakeAScript(t *testing.T) {
	for name, p := range Paths() {
		for _, w := range p {
			if w == "delete" || strings.Contains(w, "sieve") {
				t.Errorf("%s: %q in %q", name, w, p)
			}
		}
	}
	bt := reflect.TypeOf(Builder{})
	for i := 0; i < bt.NumMethod(); i++ {
		name := bt.Method(i).Name
		n := strings.ToLower(name)
		if strings.Contains(n, "delete") || strings.Contains(n, "remove") {
			t.Errorf("Builder has a method %s", name)
		}
		if (strings.Contains(n, "sieve") || strings.Contains(n, "script")) && !slices.Contains(scriptBuilders, name) {
			t.Errorf("Builder has a method %s that takes a script, and only %q may", name, scriptBuilders)
		}
	}
	for _, typ := range []reflect.Type{reflect.TypeOf(FilterSpec{}), reflect.TypeOf(FilterCondition{})} {
		for i := 0; i < typ.NumField(); i++ {
			if n := strings.ToLower(typ.Field(i).Name); strings.Contains(n, "sieve") || strings.Contains(n, "script") || strings.Contains(n, "disabled") {
				t.Errorf("%s has a field %s", typ.Name(), typ.Field(i).Name)
			}
		}
	}
	sieve := map[Name]bool{FiltersCreateSieve: true, FiltersUpdateSieve: true}
	checked := 0
	for name, argv := range every(t, Builder{Profile: "p"}) {
		hasSieve := false
		for _, a := range argv {
			flag, _, _ := strings.Cut(a, "=")
			if flag == "--disabled" || a == "delete" {
				t.Errorf("%s: %q in %q", name, a, argv)
			}
			hasSieve = hasSieve || flag == "--sieve"
		}
		// The two new builders always have it, and no other builder ever has.
		if hasSieve != sieve[name] {
			t.Errorf("%s: --sieve is %v in %q", name, hasSieve, argv)
		}
		checked++
	}
	if checked != len(Paths()) {
		t.Errorf("%d argument lists were checked, the map has %d commands", checked, len(Paths()))
	}
	// FilterRename shares its command with FilterUpdate, so `every` cannot hold both.
	rename, err := Builder{Profile: "p"}.FilterRename(id1, "New")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range rename {
		if flag, _, _ := strings.Cut(a, "="); flag == "--disabled" || flag == "--sieve" || a == "delete" {
			t.Errorf("rename: %q in %q", a, rename)
		}
	}
	// A value that spells --sieve is a value, after its own flag, in the builders of a rule.
	b := Builder{}
	argv, err := b.FilterCreate(FilterSpec{Name: "--sieve=x", Conditions: []FilterCondition{{Field: FieldSubject, Comparator: Contains, Value: "--sieve=x"}}, Into: "--sieve=x"})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range argv {
		if strings.HasPrefix(a, "--sieve") {
			t.Errorf("a flag --sieve: %q", argv)
		}
	}
	// And the two new ones never build --disabled or delete, whatever the values.
	for _, h := range hostileScripts {
		for _, c := range sieveCommands(t, h) {
			for _, a := range c.Argv {
				if flag, _, _ := strings.Cut(a, "="); flag == "--disabled" || a == "delete" {
					t.Errorf("%q in %q", a, c.Argv)
				}
			}
		}
	}
}

// hostileScripts are scripts that would be a flag, a second argument or a different
// command if they were ever put in an argument list.
var hostileScripts = []string{
	"--", "--sieve=x", "--yes", "-", "-y", "--disabled", "--name=x", "delete",
	"require [\"fileinto\"];\nfileinto \"A\";\n", "if header :contains \"subject\" \"it's\" { discard; }",
	"require \"x\";\r\nset \"a\" text:\r\nhello\r\n.\r\n;\r\n", "  indented;\n\n\n", "\tkeep;", "-- not a flag\nkeep;",
	"éłąż \u2028 \x00 keep;", strings.Repeat("keep;\n", 100000),
}

// sieveCommands is what both builders make of a script, with a name that is also a flag.
func sieveCommands(t *testing.T, script string) []Command {
	t.Helper()
	b := Builder{Profile: "p"}
	create, err := b.FilterCreateSieve("--sieve=x", script)
	if err != nil {
		t.Fatalf("create %q: %v", script, err)
	}
	named, err := b.FilterUpdateSieve(id1, script, "--yes")
	if err != nil {
		t.Fatalf("update %q: %v", script, err)
	}
	unnamed, err := b.FilterUpdateSieve(id1, script, "")
	if err != nil {
		t.Fatalf("update %q: %v", script, err)
	}
	return []Command{create, named, unnamed}
}

// The script is the standard input, byte for byte, and never an argument: what it
// starts with, and what it holds, change nothing about the argument list.
func TestAScriptIsStandardInputByteForByteAndNeverAnArgument(t *testing.T) {
	b := Builder{Profile: "p"}
	common := []string{"--output=json", "--quiet=true", "--no-input=true", "--no-log=true", "--profile=p"}
	for _, h := range hostileScripts {
		create, err := b.FilterCreateSieve("--sieve=x", h)
		if err != nil {
			t.Fatalf("create %q: %v", h, err)
		}
		if want := append(append([]string{"mail", "settings", "filters", "create"}, common...), "--name=--sieve=x", "--sieve=-"); !slices.Equal(create.Argv, want) || create.Stdin != h {
			t.Errorf("create %.40q:\n got %q, stdin %.40q\nwant %q", h, create.Argv, create.Stdin, want)
		}
		named, err := b.FilterUpdateSieve(id1, h, "--yes")
		if err != nil {
			t.Fatalf("update %q: %v", h, err)
		}
		if want := append(append([]string{"mail", "settings", "filters", "update"}, common...), "--name=--yes", "--sieve=-", "--", id1); !slices.Equal(named.Argv, want) || named.Stdin != h {
			t.Errorf("update with a name %.40q:\n got %q, stdin %.40q\nwant %q", h, named.Argv, named.Stdin, want)
		}
		// With no name, --name is not passed at all: the filter keeps its name.
		unnamed, err := b.FilterUpdateSieve(id1, h, "")
		if err != nil {
			t.Fatalf("update %q: %v", h, err)
		}
		if want := append(append([]string{"mail", "settings", "filters", "update"}, common...), "--sieve=-", "--", id1); !slices.Equal(unnamed.Argv, want) || unnamed.Stdin != h {
			t.Errorf("update with no name %.40q:\n got %q, stdin %.40q\nwant %q", h, unnamed.Argv, unnamed.Stdin, want)
		}
		for _, c := range []Command{create, named, unnamed} {
			for _, a := range c.Argv {
				if len(h) > 3 && !strings.HasPrefix(a, "--name=") && strings.Contains(a, h) {
					t.Errorf("the script is in an argument: %.60q", a)
				}
			}
		}
	}
}

// Only a script that is empty or only white space is refused, and nothing else is: a
// script that is not valid Sieve, or is very long, goes to Proton, which says so. What
// is refused is refused before anything is built.
func TestOnlyAnEmptyOrBlankScriptIsRefused(t *testing.T) {
	b := Builder{}
	for _, blank := range []string{"", " ", "\n", "\t\r\n  \n", "\u00a0", "\u2003\n"} {
		if c, err := b.FilterCreateSieve("n", blank); !errors.Is(err, ErrEmpty) || c.Argv != nil || c.Stdin != "" {
			t.Errorf("create with %q: %+v, %v", blank, c, err)
		}
		if c, err := b.FilterUpdateSieve(id1, blank, "n"); !errors.Is(err, ErrEmpty) || c.Argv != nil || c.Stdin != "" {
			t.Errorf("update with %q: %+v, %v", blank, c, err)
		}
	}
	// A name is required to create, and not to update; an id must be a full one.
	if c, err := b.FilterCreateSieve("", "keep;"); !errors.Is(err, ErrEmpty) || c.Argv != nil {
		t.Errorf("create with no name: %+v, %v", c, err)
	}
	if c, err := b.FilterCreateSieve("a\nb", "keep;"); !errors.Is(err, ErrFilterRule) || c.Argv != nil {
		t.Errorf("create with a name that has a line break: %+v, %v", c, err)
	}
	if c, err := b.FilterUpdateSieve(id1, "keep;", "a\nb"); !errors.Is(err, ErrFilterRule) || c.Argv != nil {
		t.Errorf("update with a name that has a line break: %+v, %v", c, err)
	}
	for _, id := range []string{"", "Receipts", "short", "--sieve=x"} {
		if c, err := b.FilterUpdateSieve(id, "keep;", ""); err == nil || c.Argv != nil || c.Stdin != "" {
			t.Errorf("update of %q: %+v, %v", id, c, err)
		}
	}
	if c, err := b.FilterUpdateSieve("", "keep;", ""); !errors.Is(err, ErrEmpty) || c.Argv != nil {
		t.Errorf("update with no id: %+v, %v", c, err)
	}
	if c, err := b.FilterUpdateSieve("Receipts", "keep;", ""); !errors.Is(err, ErrNotID) || c.Argv != nil {
		t.Errorf("update of a name: %+v, %v", c, err)
	}
	// A script is not changed on its way: white space at both ends is sent.
	c, err := b.FilterCreateSieve("n", "\n\n keep; \n\n")
	if err != nil || c.Stdin != "\n\n keep; \n\n" {
		t.Errorf("a script with white space at its ends: %q, %v", c.Stdin, err)
	}
}

func TestNoFilterCommandHasADryRun(t *testing.T) {
	for name, argv := range stageFive(t, Builder{}) {
		if slices.Contains(argv, "--dry-run=true") {
			t.Errorf("%s: %q", name, argv)
		}
	}
}
