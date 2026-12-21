package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/backendlock"
)

const (
	notes       = "https://github.com/roman-16/proton-cli/releases/tag/v5.7.0"
	notesPinned = "https://github.com/roman-16/proton-cli/releases/tag/v5.10.1"
)

func lock(t *testing.T) *backendlock.Lock {
	t.Helper()
	l, err := backendlock.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// cli runs the command like the workflow does and returns the exit code, the
// stdout, the stderr and the body it wrote ("" when it wrote none).
func cli(t *testing.T, args ...string) (int, string, string, string) {
	t.Helper()
	body := filepath.Join(t.TempDir(), "body.md")
	var out, errOut bytes.Buffer
	code := run(append(args, "--body-file", body), &out, &errOut, lock(t))
	got, _ := os.ReadFile(body)
	return code, out.String(), errOut.String(), string(got)
}

func TestCleanAndCurrentDoesNothing(t *testing.T) {
	l := lock(t)
	code, out, errOut, body := cli(t, "--latest-tag", l.Tag, "--latest-url", notesPinned, "--govulncheck", "testdata/clean.json")
	if code != 0 || out != "none\n" || errOut != "" || body != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q, body %q", code, out, errOut, body)
	}
}

func TestCleanAndCurrentClosesAnOpenIssue(t *testing.T) {
	l := lock(t)
	code, out, _, body := cli(t, "--latest-tag", l.Tag, "--latest-url", notesPinned, "--govulncheck", "testdata/clean.json", "--issue-open=true")
	if code != 0 || out != "close\n" || body != "" {
		t.Fatalf("exit %d, stdout %q, body %q", code, out, body)
	}
}

func TestAnOlderPinCreatesTheIssueWithBothTagsAndTheNotesLink(t *testing.T) {
	code, out, _, body := cli(t, "--pinned-tag", "v5.5.0", "--latest-tag", "v5.7.0", "--latest-url", notes,
		"--govulncheck", "testdata/clean.json", "--run-url", "https://example.invalid/run/1")
	if code != 0 || out != "create\n" {
		t.Fatalf("exit %d, stdout %q", code, out)
	}
	for _, want := range []string{"`v5.5.0`", "`v5.7.0`", "(" + notes + ")", "none", "https://example.invalid/run/1", "Moving the pin"} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q:\n%s", want, body)
		}
	}
}

func TestAnOlderPinUpdatesAnOpenIssue(t *testing.T) {
	code, out, _, body := cli(t, "--pinned-tag", "v5.5.0", "--latest-tag", "v5.7.0", "--latest-url", notes,
		"--govulncheck", "testdata/clean.json", "--issue-open=true")
	if code != 0 || out != "update\n" || !strings.Contains(body, "`v5.7.0`") {
		t.Fatalf("exit %d, stdout %q, body %q", code, out, body)
	}
}

func TestAFindingCreatesTheIssueNamingEachIDOnce(t *testing.T) {
	l := lock(t)
	code, out, _, body := cli(t, "--latest-tag", l.Tag, "--latest-url", notesPinned, "--govulncheck", "testdata/finding.json")
	if code != 0 || out != "create\n" {
		t.Fatalf("exit %d, stdout %q", code, out)
	}
	if strings.Count(body, "`GO-2026-1234`") != 1 || strings.Count(body, "`GO-2026-0042`") != 1 {
		t.Fatalf("each ID should appear once:\n%s", body)
	}
	if strings.Index(body, "GO-2026-0042") > strings.Index(body, "GO-2026-1234") {
		t.Fatalf("IDs should be sorted:\n%s", body)
	}
	if !strings.Contains(body, "`"+l.Tag+"`, the same as the pin") {
		t.Fatalf("body should say the pin is current:\n%s", body)
	}
}

func TestAFindingUpdatesAnOpenIssue(t *testing.T) {
	l := lock(t)
	code, out, _, _ := cli(t, "--latest-tag", l.Tag, "--latest-url", notesPinned, "--govulncheck", "testdata/finding.json", "--issue-open=true")
	if code != 0 || out != "update\n" {
		t.Fatalf("exit %d, stdout %q", code, out)
	}
}

func TestOutputThatIsNotACompleteScanIsAnErrorWithNoAction(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"empty":     "",
		"truncated": `{"config":{"scan_mode":"binary"}` + "\n" + `{"finding":{"osv":"GO-2026-1`,
		"noconfig":  `{"progress":{"message":"x"}}` + "\n",
		"noid":      `{"config":{}}` + "\n" + `{"finding":{"trace":[]}}` + "\n",
	} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		code, out, errOut, body := cli(t, "--pinned-tag", "v5.5.0", "--latest-tag", "v5.7.0", "--latest-url", notes, "--govulncheck", p, "--issue-open=true")
		if code != 1 || out != "" || body != "" || errOut == "" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, body %q", name, code, out, errOut, body)
		}
	}
	if code, out, _, _ := cli(t, "--latest-tag", "v5.7.0", "--latest-url", notes, "--govulncheck", filepath.Join(dir, "missing")); code != 1 || out != "" {
		t.Errorf("a missing file: exit %d, stdout %q", code, out)
	}
}

func TestMissingOrExtraArgumentsAreAUsageError(t *testing.T) {
	for _, args := range [][]string{
		{"--latest-url", notes, "--govulncheck", "testdata/clean.json"},
		{"--latest-tag", "v5.7.0", "--govulncheck", "testdata/clean.json"},
		{"--latest-tag", "v5.7.0", "--latest-url", notes},
		{"--latest-tag", "v5.7.0", "--latest-url", notes, "--govulncheck", "testdata/clean.json", "extra"},
		{"--nope"},
	} {
		if code, out, _, _ := cli(t, args...); code != 2 || out != "" {
			t.Errorf("%v: exit %d, stdout %q", args, code, out)
		}
	}
}

func TestDecideTable(t *testing.T) {
	for _, c := range []struct {
		pinned, latest string
		findings       []string
		open           bool
		want           string
	}{
		{"v1", "v1", nil, false, ActionNone},
		{"v1", "v1", nil, true, ActionClose},
		{"v1", "v2", nil, false, ActionCreate},
		{"v1", "v2", nil, true, ActionUpdate},
		{"v1", "v1", []string{"GO-1"}, false, ActionCreate},
		{"v1", "v1", []string{"GO-1"}, true, ActionUpdate},
		{"v2", "v1", nil, false, ActionCreate}, // any difference counts
	} {
		if got, _ := Decide(Input{PinnedTag: c.pinned, LatestTag: c.latest, Findings: c.findings, IssueOpen: c.open}); got != c.want {
			t.Errorf("%+v: got %s, want %s", c, got, c.want)
		}
	}
}

func TestCommentOnlyForANewResult(t *testing.T) {
	recorded := Body(Input{PinnedTag: "v1", LatestTag: "v2", LatestURL: "u", Findings: []string{"GO-1", "GO-2"}, PinnedRepo: "o/r"})
	same := Input{LatestTag: "v2", Findings: []string{"GO-1", "GO-2"}, RunURL: "https://example.invalid/run/2"}
	if c := Comment(same, recorded); c != "" {
		t.Errorf("unchanged result commented: %q", c)
	}
	for name, c := range map[string]struct {
		in   Input
		body string
		want []string
	}{
		"release":       {Input{LatestTag: "v3", Findings: same.Findings}, recorded, []string{"`v3` (was `v2`)"}},
		"new vuln":      {Input{LatestTag: "v2", Findings: []string{"GO-1", "GO-2", "GO-3"}}, recorded, []string{"`GO-3`"}},
		"vulns cleared": {Input{LatestTag: "v2"}, recorded, []string{"no known vulnerabilities"}},
		"unreadable":    {Input{LatestTag: "v2"}, "edited by hand", []string{"could not be read"}},
	} {
		got := Comment(c.in, c.body)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: comment %q lacks %q", name, got, w)
			}
		}
	}
	if c := Comment(Input{LatestTag: "v3", RunURL: "https://example.invalid/run/2"}, recorded); !strings.Contains(c, "https://example.invalid/run/2") {
		t.Errorf("comment lacks the run link: %q", c)
	}
}

func TestCommentFileWrittenOnlyOnUpdateWithANewResult(t *testing.T) {
	l := lock(t)
	dir := t.TempDir()
	cur := filepath.Join(dir, "current.md")
	// The body the first run writes for a finding on a current pin.
	_, _, _, first := cli(t, "--latest-tag", l.Tag, "--latest-url", notesPinned, "--govulncheck", "testdata/finding.json")
	if err := os.WriteFile(cur, []byte(first), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(vuln, latest string) (string, string) {
		cf := filepath.Join(dir, "comment.md")
		_ = os.Remove(cf)
		code, out, errOut, _ := cli(t, "--latest-tag", latest, "--latest-url", notesPinned, "--govulncheck", vuln,
			"--issue-open=true", "--current-body-file", cur, "--comment-file", cf)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		got, _ := os.ReadFile(cf)
		return out, string(got)
	}
	if out, c := run("testdata/finding.json", l.Tag); out != "update\n" || c != "" {
		t.Errorf("unchanged: stdout %q, comment %q", out, c)
	}
	if out, c := run("testdata/finding.json", "v9.9.9"); out != "update\n" || !strings.Contains(c, "`v9.9.9` (was `"+l.Tag+"`)") {
		t.Errorf("new release: stdout %q, comment %q", out, c)
	}
	// A clean result closes the issue and never comments here.
	if out, c := run("testdata/clean.json", l.Tag); out != "close\n" || c != "" {
		t.Errorf("clean: stdout %q, comment %q", out, c)
	}
}
