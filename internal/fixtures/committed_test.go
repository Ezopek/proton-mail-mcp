package fixtures

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/redact"
)

// repoRoot is the directory with go.mod above the test's.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test")
		}
		dir = parent
	}
}

// Every fixture set committed to the repository passes the leak lint. A tree
// with no set at all is a failure too, so the test cannot pass on nothing.
func TestEveryCommittedFixtureSetPassesTheLeakLint(t *testing.T) {
	findings, sets, err := LintTree(filepath.Join(repoRoot(t), "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	if sets == 0 {
		t.Fatal("no committed fixture set was found under testdata: the lint looked at nothing")
	}
	for _, f := range findings {
		t.Error(f)
	}
}

var (
	emailInText = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+`)
	urlInText   = regexp.MustCompile(`https?://[^\s"'<>\\)\]]+`)
)

// The help texts recorded from the real backend are public text of the
// project. They may hold example addresses on the reserved example domains and
// links to the project's own documentation, and nothing else.
func TestTheCommittedBackendTextsHoldNothingPrivate(t *testing.T) {
	found := 0
	err := filepath.WalkDir(filepath.Join(repoRoot(t), "testdata"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".txt") {
			return err
		}
		found++
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(b)
		for _, m := range emailInText.FindAllString(text, -1) {
			if !strings.HasSuffix(m, "@example.com") && !strings.HasSuffix(m, "@example.test") {
				t.Errorf("%s: an address that is not on an example domain", path)
			}
		}
		for _, m := range urlInText.FindAllString(text, -1) {
			if !strings.HasPrefix(m, "https://proton-cli.lerchster.dev/") {
				t.Errorf("%s: a link outside the project's documentation: %s", path, m)
			}
		}
		if redact.String(text) != text {
			t.Errorf("%s: holds something shaped like a secret", path)
		}
		for _, private := range []string{"/home/", "/tmp/", "/mnt/", "/Users/"} {
			if strings.Contains(text, private) {
				t.Errorf("%s: holds a path (%s)", path, private)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found == 0 {
		t.Fatal("no recorded text was found")
	}
}
