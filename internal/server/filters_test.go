package server_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/fixtures"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
)

var filterA, filterB = fullIDOf(4), fullIDOf(5)

// stage5Runs reads the set recorded for stage 5 with the placeholders of the two
// filters (id-4 and id-5) replaced by full synthetic ids. The folder (name-1) and
// the label (name-2) keep their recorded names.
func stage5Runs(t *testing.T) []fakebackend.Run {
	t.Helper()
	runs := recordedRuns(t, "recorded-stage5", 4, 5)
	if len(runs) != 15 {
		t.Fatalf("the stage-5 set has %d runs, want 15", len(runs))
	}
	return runs
}

func nameCondition() []map[string]any {
	return []map[string]any{{"field": "subject", "comparator": "contains", "value": "name-4"}}
}

// The recorded sequence of the filters, through the tools, in the order the
// recorder made it. Every recorded run is started by some call, except the three
// that make the message the recorder applied the filter to (a list, a send and the
// addresses): no filter tool starts them.
func TestTheFilterToolsAnswerFromTheRecordedStage5Set(t *testing.T) {
	runs := stage5Runs(t)
	f := fakebackend.New(t, runs...)
	cs := connect(t, f, t.TempDir())

	if l := decode(t, ok(t, cs, "list_filters", nil)); l["count"] != float64(0) || len(l["filters"].([]any)) != 0 {
		t.Errorf("list_filters = %v", l)
	}
	created := decode(t, ok(t, cs, "create_filter", map[string]any{
		"name": "name-3", "conditions": nameCondition(), "into": "name-1", "labels": []string{"name-2"},
	}))
	if created["action"] != "created" || created["id"] != filterA || created["name"] != "name-3" {
		t.Errorf("create_filter = %v", created)
	}

	// create -> get: the filter reads back as the rule that was given, enabled, with
	// the folder first among the labels.
	got := decode(t, ok(t, cs, "get_filter", map[string]any{"id": filterA}))
	rule := got["rule"].(map[string]any)
	wantConds := []any{map[string]any{"field": "subject", "comparator": "contains", "value": "name-4"}}
	if got["id"] != filterA || got["name"] != "name-3" || got["status"] != float64(1) ||
		!jsonEqual(t, rule["conditions"], wantConds) || !jsonEqual(t, rule["labels"], []any{"name-1", "name-2"}) {
		t.Errorf("get_filter = %v", got)
	}

	updated := decode(t, ok(t, cs, "update_filter", map[string]any{
		"id": filterA, "name": "name-6", "conditions": nameCondition(), "into": "name-1", "labels": []string{"name-2"}, "mark_read": true,
	}))
	if updated["action"] != "updated" || updated["id"] != filterA || updated["name"] != "name-6" {
		t.Errorf("update_filter = %v", updated)
	}
	check := func(tool string, ids []string, action string) {
		t.Helper()
		r := resultOf(t, ok(t, cs, tool, map[string]any{"ids": ids}))
		if r.Action != action || r.Requested != len(ids) || r.Changed != len(ids) || !slices.Equal(r.ChangedIDs, ids) || !r.Complete || r.Warning != "" {
			t.Errorf("%s = %+v, want %s of %v, complete", tool, r, action, ids)
		}
	}
	check("disable_filters", []string{filterA}, "disabled")
	check("enable_filters", []string{filterA}, "enabled")
	second := decode(t, ok(t, cs, "create_filter", map[string]any{
		"name": "name-7", "conditions": []map[string]any{{"field": "subject", "comparator": "contains", "value": "name-8"}}, "star": true,
	}))
	if second["id"] != filterB {
		t.Errorf("second create_filter = %v", second)
	}
	check("reorder_filters", []string{filterB, filterA}, "reordered")
	applied := decode(t, ok(t, cs, "apply_filters", map[string]any{"ids": []string{filterA}}))
	if applied["action"] != "applied" || applied["count"] != float64(1) || applied["name"] != "name-6" {
		t.Errorf("apply_filters = %v", applied)
	}
	check("disable_filters", []string{filterA, filterB}, "disabled")

	used := map[string]bool{}
	for _, c := range f.Calls(t) {
		used[strings.Join(fixtures.Normalize(c.Argv), "\x00")] = true
		if c.Stdin != "" {
			t.Errorf("stdin %q for %v", c.Stdin, c.Argv)
		}
	}
	for _, r := range runs {
		notAFilterTool := r.Argv[1] == "messages" || (r.Argv[1] == "settings" && r.Argv[2] == "addresses")
		if key := strings.Join(fixtures.Normalize(r.Argv), "\x00"); !used[key] && !notAFilterTool {
			t.Errorf("no call started the recorded run %q", r.Argv)
		}
	}
}

func jsonEqual(t *testing.T, a, b any) bool {
	t.Helper()
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// The folder and the labels reach the backend by name, resolved among the
// account's own the way the change tools do it. The cases whose argument list was
// recorded are answered by the recording; for the others only the argument list
// that reached the backend is checked, and the call itself is an error because no
// run was recorded for it.
func TestAFilterTakesTheNamesOfTheAccountsOwnFoldersAndLabels(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	cond := protoncmd.FilterCondition{Field: protoncmd.FieldSubject, Comparator: protoncmd.Contains, Value: "name-4"}
	// The recorded account has one folder, name-1 (id-2), and one label, name-2 (id-3).
	// Two own folders, one named like a system folder, tell an own folder from a system name.
	own := fakebackend.Run{Argv: b.Folders(), Stdout: `{"folders":[{"id":"folder-1","name":"Receipts","path":"Receipts"},{"id":"folder-2","name":"spam","path":"spam"}],"count":2,"total":2}`}
	for _, c := range []struct {
		into, label, wantInto string
		synthetic             bool
	}{
		{"name-1", "name-2", "name-1", false}, // recorded
		{"NAME-1", "NAME-2", "name-1", false}, // the name, not the case the caller used
		{"id-2", "id-3", "name-1", false},     // an id gives the name
		{"archive", "name-2", "Archive", false},
		{"TRASH", "name-2", "Trash", false},
		{"inbox", "name-2", "Inbox", false},
		{"Spam", "name-2", "Spam", false},
		{"Receipts", "name-2", "Receipts", true},
		{"folder-1", "id-3", "Receipts", true},
		{"spam", "name-2", "spam", true}, // an own folder wins over a system name
		{"Spam", "name-2", "spam", true},
	} {
		runs := stage5Runs(t)
		if c.synthetic {
			runs = []fakebackend.Run{own, recordedRun(t, "recorded-stage5", b.Labels())}
		}
		want, err := b.FilterCreate(protoncmd.FilterSpec{Name: "name-3", Conditions: []protoncmd.FilterCondition{cond}, Into: c.wantInto, Labels: []string{"name-2"}})
		if err != nil {
			t.Fatal(err)
		}
		f := fakebackend.New(t, runs...)
		cs := connect(t, f, t.TempDir())
		text, isErr := call(t, cs, "create_filter", map[string]any{
			"name": "name-3", "conditions": nameCondition(), "into": c.into, "labels": []string{c.label},
		})
		recorded := c.wantInto == "name-1"
		if recorded && (isErr || decode(t, text)["id"] != filterA) {
			t.Errorf("%+v: %s", c, text)
		}
		var sent []string
		for _, call := range f.Calls(t) {
			if slices.Contains(call.Argv, "create") {
				sent = call.Argv
			}
		}
		if !slices.Equal(fixtures.Normalize(sent), fixtures.Normalize(want)) {
			t.Errorf("%+v: backend was run with %q, want %q", c, sent, want)
		}
	}
}

// What the names refuse is refused before any filter command starts, for a new
// filter and for a change of one.
func TestAFilterRefusesNamesThatAreNotTheAccountsOwnOrASystemFolder(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	folders := fakebackend.Run{Argv: b.Folders(), Stdout: `{"folders":[{"id":"folder-1","name":"Receipts","path":"Receipts"}],"count":1,"total":1}`}
	f := fakebackend.New(t, folders, recordedRun(t, "recorded-stage5", b.Labels()))
	cs := connect(t, f, t.TempDir())
	for _, tool := range []string{"create_filter", "update_filter"} {
		for _, c := range []struct {
			into, label string
			want        []string
		}{
			{"Updates", "name-2", []string{"Updates", "refused", "inbox, archive, spam and trash"}},
			{"Social", "name-2", []string{"Social", "refused"}},
			{"Starred", "name-2", []string{"Starred", "refused"}},
			{"All Mail", "name-2", []string{"refused"}},
			{"no such folder", "name-2", []string{"no such folder", "refused"}},
			{" archive", "name-2", []string{"refused"}},
			{"0", "name-2", []string{"refused"}},
			{"archive", "Starred", []string{"Starred", "no label", "refused"}},
			{"archive", "no such label", []string{"no such label", "no label"}},
		} {
			args := map[string]any{"name": "n", "conditions": nameCondition(), "into": c.into, "labels": []string{c.label}}
			if tool == "update_filter" {
				args["id"] = filterA
			}
			wantError(t, cs, tool, args, c.want...)
		}
	}
	for _, call := range f.Calls(t) {
		if slices.Contains(call.Argv, "filters") {
			t.Errorf("a filter command was started: %v", call.Argv)
		}
	}
}

func TestTwoLabelsOfOneNameAreRefusedForAFilter(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	two := `{"labels":[{"id":"a1","name":"Work","path":"Work"},{"id":"a2","name":"work","path":"work"}],"count":2,"total":2}`
	f := fakebackend.New(t, fakebackend.Run{Argv: b.Labels(), Stdout: two})
	cs := connect(t, f, t.TempDir())
	wantError(t, cs, "create_filter", map[string]any{"name": "n", "conditions": nameCondition(), "labels": []string{"Work"}}, "more than one", "a1", "a2")
	if len(f.Calls(t)) != 1 {
		t.Errorf("calls: %v", f.Calls(t))
	}
}

// A rule the builder refuses never starts the backend, not even to read a list.
func TestWhatTheBuildersRefuseNeverStartsTheBackendForFilters(t *testing.T) {
	f := fakebackend.New(t)
	cs := connect(t, f, t.TempDir())
	cond := nameCondition()
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"create_filter", map[string]any{"name": "", "conditions": cond, "star": true}},
		{"create_filter", map[string]any{"name": "n", "star": true}},
		{"create_filter", map[string]any{"name": "n", "conditions": cond}},
		{"create_filter", map[string]any{"name": "n", "conditions": cond, "star": true, "match": "some"}},
		{"create_filter", map[string]any{"name": "n", "star": true, "conditions": []map[string]any{{"field": "body", "comparator": "contains", "value": "x"}}}},
		{"create_filter", map[string]any{"name": "n", "star": true, "conditions": []map[string]any{{"field": "subject", "comparator": "like", "value": "x"}}}},
		{"create_filter", map[string]any{"name": "n", "star": true, "conditions": []map[string]any{{"field": "subject", "comparator": "contains"}}}},
		{"create_filter", map[string]any{"name": "n", "star": true, "conditions": []map[string]any{{"field": "subject", "comparator": "contains", "value": "a\nb"}}}},
		{"create_filter", map[string]any{"name": "n", "star": true, "conditions": []map[string]any{{"field": "attachments", "comparator": "contains", "value": "x"}}}},
		{"update_filter", map[string]any{"id": "short", "conditions": cond, "star": true}},
		{"update_filter", map[string]any{"id": filterA, "conditions": cond}},
		{"get_filter", map[string]any{"id": "Filter name"}},
		{"get_filter", map[string]any{"id": ""}},
		{"enable_filters", map[string]any{"ids": []string{}}},
		{"enable_filters", map[string]any{"ids": []string{"Filter name"}}},
		{"disable_filters", map[string]any{"ids": []string{filterA, ""}}},
		{"reorder_filters", map[string]any{"ids": []string{"x"}}},
		{"apply_filters", map[string]any{"ids": []string{}}},
		{"apply_filters", map[string]any{"ids": []string{"name-1"}}},
	} {
		wantError(t, cs, c.tool, c.args)
	}
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("the backend was started: %v", calls)
	}
}

// No tool listed here starts a command that deletes a filter, takes a script or
// confirms for the user, whatever it is given: --sieve is not among the allowed
// flags, so any of these tools building one fails. The two tools that take a script
// are held by TestNoSieveToolCanBuildADeleteADisabledOrAYes.
func TestNoFilterToolCanBuildADeleteASieveOrAYes(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	hostile := []string{"--yes", "-y", "--sieve=x", "delete", "--", "--all", "--into=trash", "--disabled"}
	f := fakebackend.New(t,
		fakebackend.Run{Argv: b.Folders(), Stdout: `{"folders":[{"id":"folder-1","name":"--yes","path":"--yes"}],"count":1,"total":1}`},
		fakebackend.Run{Argv: b.Labels(), Stdout: `{"labels":[{"id":"label-1","name":"--sieve=x","path":"--sieve=x"}],"count":1,"total":1}`})
	cs := connect(t, f, t.TempDir())
	for _, h := range hostile {
		rule := map[string]any{
			"conditions": []map[string]any{{"field": "subject", "comparator": "contains", "value": h}, {"field": "sender", "not": true, "comparator": "is", "value": h}},
			"into":       "--yes", "labels": []string{"--sieve=x"},
		}
		create, update := map[string]any{"name": h}, map[string]any{"name": h, "id": filterA}
		for k, v := range rule {
			create[k], update[k] = v, v
		}
		call(t, cs, "create_filter", create)
		call(t, cs, "update_filter", update)
		for _, tool := range []string{"enable_filters", "disable_filters", "reorder_filters", "apply_filters"} {
			call(t, cs, tool, map[string]any{"ids": []string{h, filterA}})
		}
		call(t, cs, "get_filter", map[string]any{"id": h})
	}
	// Whatever the tools were given, every argument that starts a flag is one the
	// builder writes, and the words of the command never include delete.
	allowed := []string{"--output", "--quiet", "--no-input", "--no-log", "--profile", "--name", "--match", "--if", "--into", "--label", "--mark-read", "--star"}
	n := 0
	for _, c := range f.Calls(t) {
		if !slices.Contains(c.Argv, "filters") {
			continue
		}
		n++
		for i, a := range c.Argv {
			flag, _, _ := strings.Cut(a, "=")
			if a == "--" {
				break
			}
			if i < 4 && !strings.HasPrefix(a, "-") { // mail settings filters <verb>
				if a == "delete" {
					t.Errorf("a delete: %q", c.Argv)
				}
				continue
			}
			if strings.HasPrefix(a, "-") && !slices.Contains(allowed, flag) {
				t.Errorf("an argument %q in %q", a, c.Argv)
			}
		}
		if c.Stdin != "" {
			t.Errorf("stdin %q for %v", c.Stdin, c.Argv)
		}
	}
	if n == 0 {
		t.Fatal("no filter command was started")
	}
}

func TestEveryFailureOfAFilterRunIsAToolError(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	cond := nameCondition()
	create, err := b.FilterCreate(protoncmd.FilterSpec{Name: "n", Conditions: []protoncmd.FilterCondition{{Field: protoncmd.FieldSubject, Comparator: protoncmd.Contains, Value: "name-4"}}, Star: true})
	if err != nil {
		t.Fatal(err)
	}
	update, _ := b.FilterUpdate(filterA, protoncmd.FilterSpec{Conditions: []protoncmd.FilterCondition{{Field: protoncmd.FieldSubject, Comparator: protoncmd.Contains, Value: "name-4"}}, Star: true})
	enable, _ := b.FilterEnable(filterA, filterB)
	reorder, _ := b.FilterReorder(filterB, filterA)
	apply, _ := b.FilterApply(filterA, filterB)
	get, _ := b.FilterGet(filterA)
	result := func(action string, count int, ids ...string) string {
		out, _ := json.Marshal(map[string]any{"action": action, "count": count, "dry_run": false, "kind": "filter", "ids": ids})
		return string(out)
	}
	for _, c := range []struct {
		name string
		run  fakebackend.Run
		tool string
		args map[string]any
		want string
	}{
		{"exit 1", fakebackend.Run{Argv: create, Stderr: "Error: a filter with that name exists\n", Exit: 1}, "create_filter", map[string]any{"name": "n", "conditions": cond, "star": true}, "exists"},
		{"creation reaches no filter", fakebackend.Run{Argv: create, Stdout: result("created", 0)}, "create_filter", map[string]any{"name": "n", "conditions": cond, "star": true}, "exactly the one filter"},
		{"creation reaches two", fakebackend.Run{Argv: create, Stdout: result("created", 2, filterA, filterB)}, "create_filter", map[string]any{"name": "n", "conditions": cond, "star": true}, "exactly the one filter"},
		{"a dry run", fakebackend.Run{Argv: create, Stdout: `{"action":"created","count":1,"dry_run":true,"ids":["` + filterA + `"]}`}, "create_filter", map[string]any{"name": "n", "conditions": cond, "star": true}, "proton"},
		{"another action", fakebackend.Run{Argv: create, Stdout: result("updated", 1, filterA)}, "create_filter", map[string]any{"name": "n", "conditions": cond, "star": true}, "proton"},
		{"update of another filter", fakebackend.Run{Argv: update, Stdout: result("updated", 1, filterB)}, "update_filter", map[string]any{"id": filterA, "conditions": cond, "star": true}, "exactly the one filter"},
		{"enable reports another filter", fakebackend.Run{Argv: enable, Stdout: result("enabled", 2, filterA, fullIDOf(9))}, "enable_filters", map[string]any{"ids": []string{filterA, filterB}}, "other filters"},
		{"reorder reaches none", fakebackend.Run{Argv: reorder, Stdout: result("reordered", 0)}, "reorder_filters", map[string]any{"ids": []string{filterB, filterA}}, "no change to any of the 2 filters"},
		{"apply counts fewer", fakebackend.Run{Argv: apply, Stdout: result("applied", 1)}, "apply_filters", map[string]any{"ids": []string{filterA, filterB}}, "1 filters applied, 2 were asked"},
		{"get fails", fakebackend.Run{Argv: get, Stderr: "Error: no filter\n", Exit: 3}, "get_filter", map[string]any{"id": filterA}, "no filter"},
		{"get is not JSON", fakebackend.Run{Argv: get, Stdout: "ok"}, "get_filter", map[string]any{"id": filterA}, "proton"},
	} {
		runs := []fakebackend.Run{c.run}
		if strings.HasSuffix(c.tool, "create_filter") || c.tool == "update_filter" {
			runs = append(runs, fakebackend.Run{Argv: b.Folders(), Stdout: `{"folders":[],"count":0,"total":0}`})
		}
		cs := connect(t, fakebackend.New(t, runs...), t.TempDir())
		t.Run(c.name, func(t *testing.T) { wantError(t, cs, c.tool, c.args, c.want) })
	}
}

// The descriptions say what a model has to know before it makes or turns on a filter,
// and the annotations are the ones the change tools have.
func TestTheFilterToolsSayWhatAFilterDoes(t *testing.T) {
	cs := connect(t, fakebackend.New(t), t.TempDir())
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	destructive := map[string]bool{"create_filter": true, "update_filter": true, "enable_filters": true, "disable_filters": true, "reorder_filters": true, "apply_filters": true}
	readOnly := map[string]bool{"list_filters": true, "get_filter": true}
	seen := 0
	for _, tool := range list.Tools {
		if !destructive[tool.Name] && !readOnly[tool.Name] {
			continue
		}
		seen++
		d := tool.Description
		for _, w := range []string{"delete", "sieve", "yes"} {
			if strings.Contains(strings.ToLower(tool.Name), w) {
				t.Errorf("tool %s", tool.Name)
			}
		}
		if destructive[tool.Name] != (tool.Annotations.DestructiveHint != nil && *tool.Annotations.DestructiveHint) || tool.Annotations.ReadOnlyHint != readOnly[tool.Name] {
			t.Errorf("%s: annotations %+v", tool.Name, tool.Annotations)
		}
		switch tool.Name {
		case "create_filter", "update_filter":
			for _, w := range []string{"all future incoming mail", "trash", "spam", "lose it", "inbox, archive, spam, trash", "own"} {
				if !strings.Contains(d, w) {
					t.Errorf("%s: the description lacks %q: %s", tool.Name, w, d)
				}
			}
		case "enable_filters", "apply_filters":
			for _, w := range []string{"trash", "spam", "lose it"} {
				if !strings.Contains(d, w) {
					t.Errorf("%s: the description lacks %q: %s", tool.Name, w, d)
				}
			}
		}
		if tool.Name == "enable_filters" && !strings.Contains(d, "all future incoming mail") {
			t.Errorf("enable_filters: %s", d)
		}
		// A filter written by hand may have no spam check, so enable_filters must not promise one.
		if tool.Name == "enable_filters" && !strings.Contains(d, "written by hand in a mail app may have no such check") {
			t.Errorf("enable_filters does not say that a filter written by hand may act on spam: %s", d)
		}
		if (tool.Name == "create_filter" || tool.Name == "update_filter") && !strings.Contains(d, "already classed as spam") {
			t.Errorf("%s does not say that a filter skips mail already classed as spam: %s", tool.Name, d)
		}
		if tool.Name == "update_filter" && !strings.Contains(d, "Replace the whole rule") {
			t.Errorf("update_filter does not say it replaces the whole rule: %s", d)
		}
		if tool.Name == "apply_filters" && !strings.Contains(d, "background") {
			t.Errorf("apply_filters does not say it runs in the background: %s", d)
		}
	}
	if seen != 8 {
		t.Errorf("%d filter tools, want 8", seen)
	}
}
