package server_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
)

// The recorded-sieve set has two filters made from a script: id-5 (name-5, renamed
// name-9 by an update, script name-10 on read-back) and id-6 (name-7, script name-8).
var sieveA, sieveB = fullIDOf(5), fullIDOf(6)

func sieveRuns(t *testing.T) []fakebackend.Run {
	t.Helper()
	runs := recordedRuns(t, "recorded-sieve", 5, 6)
	if len(runs) != 15 {
		t.Fatalf("the Sieve set has %d runs, want 15", len(runs))
	}
	return runs
}

// stdinOf is the standard input of the one call that has a Sieve flag.
func stdinOf(t *testing.T, f *fakebackend.Fake) (stdin string, argv []string) {
	t.Helper()
	n := 0
	for _, c := range f.Calls(t) {
		if slices.Contains(c.Argv, "--sieve=-") {
			stdin, argv = c.Stdin, c.Argv
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d calls with --sieve=-: %v", n, f.Calls(t))
	}
	return stdin, argv
}

// create -> get -> update -> get, answered by the recording. The script reaches
// the backend on its standard input, and what the backend reads back is the script
// that was sent.
func TestTheSieveToolsAnswerFromTheRecordedSieveSet(t *testing.T) {
	f := fakebackend.New(t, sieveRuns(t)...)
	cs := connect(t, f, t.TempDir())

	created := decode(t, ok(t, cs, "create_sieve_filter", map[string]any{"name": "name-7", "sieve": "name-8"}))
	if created["action"] != "created" || created["id"] != sieveB || created["name"] != "name-7" || len(created) != 3 {
		t.Errorf("create_sieve_filter = %v", created)
	}
	if stdin, _ := stdinOf(t, f); stdin != "name-8" {
		t.Errorf("stdin = %q, want the script", stdin)
	}
	got := decode(t, ok(t, cs, "get_filter", map[string]any{"id": sieveB}))
	if got["id"] != sieveB || got["name"] != "name-7" || got["status"] != float64(1) || got["sieve"] != "name-8" {
		t.Errorf("get_filter = %v", got)
	}

	// An update with a name, then one without: the name stays.
	renamed := decode(t, ok(t, cs, "create_sieve_filter", map[string]any{"name": "name-5", "sieve": "name-10"}))
	if renamed["id"] != sieveA {
		t.Errorf("create_sieve_filter = %v", renamed)
	}
	updated := decode(t, ok(t, cs, "update_filter_sieve", map[string]any{"id": sieveA, "sieve": "name-10", "name": "name-9"}))
	if updated["action"] != "updated" || updated["id"] != sieveA || updated["name"] != "name-9" || len(updated) != 3 {
		t.Errorf("update_filter_sieve = %v", updated)
	}
	kept := decode(t, ok(t, cs, "update_filter_sieve", map[string]any{"id": sieveB, "sieve": "name-8"}))
	if kept["action"] != "updated" || kept["id"] != sieveB || kept["name"] != "name-7" {
		t.Errorf("update_filter_sieve without a name = %v", kept)
	}
	if got := decode(t, ok(t, cs, "get_filter", map[string]any{"id": sieveA})); got["name"] != "name-9" || got["sieve"] != "name-10" || got["status"] != float64(1) {
		t.Errorf("get_filter after the update = %v", got)
	}

	// Every call that carried a script carried it on stdin, and only that.
	for _, c := range f.Calls(t) {
		if slices.Contains(c.Argv, "--sieve=-") && c.Stdin == "" {
			t.Errorf("no script on stdin for %v", c.Argv)
		}
		if !slices.Contains(c.Argv, "--sieve=-") && c.Stdin != "" {
			t.Errorf("stdin %q for %v", c.Stdin, c.Argv)
		}
	}
}

// The script reaches the builder as it is: no trimming, no line-ending change, no
// parsing, and a script that starts with "--" is content, not a flag.
func TestAScriptIsSentByteForByte(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	recordedCreate, err := b.FilterCreateSieve("name-7", "x")
	if err != nil {
		t.Fatal(err)
	}
	for _, script := range []string{
		"--sieve=x\n--yes\n",
		"--",
		"  leading and trailing  \n\n",
		"require [\"vacation\"];\r\nvacation \"zażółć\";\r\n",
		"no final newline",
		"\x00\x01 control characters \x7f",
		"# not even Sieve: ¯\\_(ツ)_/¯",
		strings.Repeat("keep;\n", 5000), // 30 KB; the fake logs a call on one line, up to 64 KB,
	} {
		f := fakebackend.New(t, sieveRuns(t)...)
		cs := connect(t, f, t.TempDir())
		ok(t, cs, "create_sieve_filter", map[string]any{"name": "name-7", "sieve": script})
		stdin, argv := stdinOf(t, f)
		if stdin != script {
			t.Errorf("a script of %d bytes reached the backend as %d bytes", len(script), len(stdin))
		}
		if !slices.Equal(argv, recordedCreate.Argv) {
			t.Errorf("argv %q, want %q", argv, recordedCreate.Argv)
		}
	}
}

// The error of a bad script is Proton's own, recorded: the generic 2001.
func TestTheRecordedRefusalOfABadScriptIsPassedThrough(t *testing.T) {
	f := fakebackend.New(t, sieveRuns(t)...)
	cs := connect(t, f, t.TempDir())
	wantError(t, cs, "create_sieve_filter", map[string]any{"name": "name-11", "sieve": "this is not Sieve"}, "2001")
	if stdin, _ := stdinOf(t, f); stdin != "this is not Sieve" {
		t.Errorf("stdin = %q", stdin)
	}

	// The same for an update, which has no recording of its own: a synthetic refusal.
	b := protoncmd.Builder{Profile: "test"}
	up, err := b.FilterUpdateSieve(sieveA, "bad", "")
	if err != nil {
		t.Fatal(err)
	}
	f = fakebackend.New(t, fakebackend.Run{Argv: up.Argv, Stderr: "Error: [HTTP 400] 2001: invalid\n", Exit: 1})
	cs = connect(t, f, t.TempDir())
	wantError(t, cs, "update_filter_sieve", map[string]any{"id": sieveA, "sieve": "bad"}, "2001")
}

// An empty or white-space script, an empty name on create and an id that is not a
// full id never start the backend.
func TestWhatTheSieveBuildersRefuseNeverStartsTheBackend(t *testing.T) {
	f := fakebackend.New(t)
	cs := connect(t, f, t.TempDir())
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"create_sieve_filter", map[string]any{"name": "n", "sieve": ""}},
		{"create_sieve_filter", map[string]any{"name": "n", "sieve": " \t\r\n "}},
		{"create_sieve_filter", map[string]any{"name": "", "sieve": "keep;"}},
		{"create_sieve_filter", map[string]any{"name": "a\nb", "sieve": "keep;"}},
		{"update_filter_sieve", map[string]any{"id": sieveA, "sieve": ""}},
		{"update_filter_sieve", map[string]any{"id": sieveA, "sieve": "\n\n"}},
		{"update_filter_sieve", map[string]any{"id": "short", "sieve": "keep;"}},
		{"update_filter_sieve", map[string]any{"id": "", "sieve": "keep;"}},
		{"update_filter_sieve", map[string]any{"id": sieveA, "sieve": "keep;", "name": "a\nb"}},
	} {
		wantError(t, cs, c.tool, c.args)
	}
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("the backend was started: %v", calls)
	}
}

// Whatever the two tools are given, the command is the builder's: no delete, no
// --disabled, no --yes, the flags of a script and nothing else, and the script on
// stdin. The tools that take no script are held by TestNoFilterToolCanBuildADeleteASieveOrAYes.
func TestNoSieveToolCanBuildADeleteADisabledOrAYes(t *testing.T) {
	hostile := []string{"--yes", "-y", "--sieve=x", "delete", "--", "--disabled", "--disabled=true", "--into=trash"}
	f := fakebackend.New(t)
	cs := connect(t, f, t.TempDir())
	for _, h := range hostile {
		call(t, cs, "create_sieve_filter", map[string]any{"name": h, "sieve": h})
		call(t, cs, "update_filter_sieve", map[string]any{"id": sieveA, "sieve": h, "name": h})
		call(t, cs, "update_filter_sieve", map[string]any{"id": h, "sieve": h})
	}
	allowed := []string{"--output", "--quiet", "--no-input", "--no-log", "--profile", "--name", "--sieve"}
	n := 0
	for _, c := range f.Calls(t) {
		n++
		if !slices.Contains(c.Argv, "filters") || !(slices.Contains(c.Argv, "create") || slices.Contains(c.Argv, "update")) || slices.Contains(c.Argv, "delete") {
			t.Errorf("not a filter create or update: %q", c.Argv)
		}
		if c.Stdin == "" {
			t.Errorf("no script on stdin for %q", c.Argv)
		}
		sieve := 0
		for _, a := range c.Argv {
			flag, _, _ := strings.Cut(a, "=")
			if a == "--" {
				break
			}
			if strings.HasPrefix(a, "-") && !slices.Contains(allowed, flag) {
				t.Errorf("an argument %q in %q", a, c.Argv)
			}
			if a == "--sieve=-" {
				sieve++
			}
		}
		if sieve != 1 {
			t.Errorf("%d --sieve=- in %q", sieve, c.Argv)
		}
	}
	if n == 0 {
		t.Fatal("no command was started")
	}
}

// What the descriptions of the tools say is what the server holds the operator to:
// the two tools that take a script carry the verified facts, and the two that turn
// on or run filters warn that a filter written elsewhere can send or delete mail.
func TestTheDescriptionsSayWhatAScriptCanDo(t *testing.T) {
	cs := connect(t, fakebackend.New(t), t.TempDir())
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	desc := map[string]string{}
	for _, tool := range list.Tools {
		desc[tool.Name] = tool.Description
		if tool.Name == "create_sieve_filter" || tool.Name == "update_filter_sieve" {
			a := tool.Annotations
			if a == nil || a.DestructiveHint == nil || !*a.DestructiveHint || a.OpenWorldHint == nil || !*a.OpenWorldHint || a.ReadOnlyHint {
				t.Errorf("%s: annotations %+v", tool.Name, a)
			}
		}
	}
	facts := []string{
		"`vacation` sends a reply from the account's address, the reply lands in Sent, and it needs a paid plan",
		"`reject` sends a bounce and deletes the original permanently",
		"`discard` on arriving mail deletes it permanently and without a trace",
		"the same `discard` through apply_filters moves existing mail to Trash",
		"`expire` deletes mail permanently at the set time, bypassing Trash",
		"through apply_filters it sets an expiry on existing mail",
		"`redirect` may send a copy to another address",
		"`stop` stops all later filters",
		"A script without Proton's spam guard also acts on mail Proton has already classed as spam",
		"generic (2001) and does not say what is wrong",
		"only an empty or blank script is refused",
	}
	for _, tool := range []string{"create_sieve_filter", "update_filter_sieve"} {
		for _, fact := range facts {
			if !strings.Contains(desc[tool], fact) {
				t.Errorf("%s does not say %q", tool, fact)
			}
		}
	}
	if d := desc["update_filter_sieve"]; !strings.Contains(d, "replaces a rule filter's rule, together with the spam guard") || !strings.Contains(d, "unless the script repeats it") {
		t.Errorf("update_filter_sieve: %s", d)
	}
	for _, tool := range []string{"enable_filters", "apply_filters"} {
		if d := desc[tool]; !strings.Contains(d, "can send mail (`vacation`, `reject`, `redirect`) or delete it permanently (`discard`, `reject`, `expire`)") {
			t.Errorf("%s: %s", tool, d)
		}
	}
	if d := desc["apply_filters"]; !strings.Contains(d, "`expire` sets an expiry on the mail that is already there") {
		t.Errorf("apply_filters: %s", d)
	}
	for name, d := range desc {
		if strings.Contains(d, "No tool takes a script") || strings.Contains(d, "no tool takes a script") {
			t.Errorf("%s still says no tool takes a script", name)
		}
	}
}
