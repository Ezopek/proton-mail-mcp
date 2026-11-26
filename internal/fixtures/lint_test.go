package fixtures

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// plant substitutes text in one file of a recorded set and returns the
// findings of the lint. The file is the first one with the extension that
// holds the anchor.
func plant(t *testing.T, ext, anchor, with string) []Finding {
	t.Helper()
	dir := writeSet(t, record(t))
	for _, n := range readNames(t, dir) {
		if !strings.HasSuffix(n, ext) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), anchor) {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, n), []byte(strings.Replace(string(b), anchor, with, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		fs, err := LintSet(dir)
		if err != nil {
			t.Fatal(err)
		}
		return fs
	}
	t.Fatalf("test bug: no %s file holds %q", ext, anchor)
	return nil
}

func TestLintPassesARecordedSet(t *testing.T) {
	fs, err := LintSet(writeSet(t, record(t)))
	if err != nil || len(fs) != 0 {
		t.Fatalf("findings %v, err %v", fs, err)
	}
}

func TestLintNamesTheFileAndTheKind(t *testing.T) {
	rawID := "UmVhbElkVGhhdFdhc05ldmVyU2NydWJiZWQtMDAx"
	cases := []struct {
		name         string
		ext, anchor  string
		with         string
		want         Kind
		mustNotQuote string
	}{
		{"e-mail appended to stderr", ".stderr", "not found", "not found reach dave.realperson@somewhere.test", KindEmail, "dave.realperson"},
		{"URL in stderr", ".stderr", "not found", "not found see https://mail.example.org/s/abc?x=1", KindURL, "mail.example.org"},
		{"prefixed token in stderr", ".stderr", "not found", "not found key sk-0123456789abcdefXYZ", KindToken, "sk-0123456789"}, // gitleaks:allow (made-up value, the input of a lint test)
		{"keyed token in stdout", ".stdout", `"has_more":false`, `"has_more":false,"api_token":"hunter2"`, KindToken, "hunter2"},
		{"unregistered ID under a key", ".stdout", `"labels":[`, `"labels":["` + rawID + `",`, KindID, rawID},
		{"unregistered name under an unknown key", ".stdout", `"has_more":false`, `"has_more":false,"memo":"Dentist"`, KindName, "Dentist"},
		{"unregistered subject", ".stdout", `"has_more":false`, `"has_more":false,"subject":"Salary review"`, KindName, "Salary"},
		{"quoted name in stderr", ".stderr", "not found", `not found for "Private Folder"`, KindName, "Private Folder"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fs := plant(t, c.ext, c.anchor, c.with)
			if len(fs) == 0 {
				t.Fatal("the planted value passed the lint")
			}
			f := fs[0]
			if f.Kind != c.want || !strings.HasSuffix(f.File, c.ext) || f.Line < 1 {
				t.Errorf("finding %+v, want kind %s in a %s file", f, c.want, c.ext)
			}
			msg := f.String()
			if !strings.Contains(msg, string(c.want)) || !strings.Contains(msg, f.File) || strings.Contains(msg, c.mustNotQuote) {
				t.Errorf("message %q lacks the file or the kind, or repeats the value", msg)
			}
		})
	}
}

func TestLintChecksArgvAndStrayFiles(t *testing.T) {
	dir := writeSet(t, record(t))
	manifest := filepath.Join(dir, "manifest.json")
	b, _ := os.ReadFile(manifest)
	if err := os.WriteFile(manifest, []byte(strings.Replace(string(b), `"mail",`, `"mail", "--from=eve.real@somewhere.test",`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	fs, err := LintSet(dir)
	if err != nil || len(fs) == 0 || fs[0].Kind != KindEmail || !strings.HasSuffix(fs[0].File, "manifest.json") {
		t.Fatalf("argv: %v %v", fs, err)
	}
	if err := os.WriteFile(manifest, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "extra.json"), []byte(`{"owner":"frank.real@somewhere.test"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	fs, err = LintSet(dir)
	if err != nil || len(fs) == 0 || fs[0].Kind != KindEmail || !strings.HasSuffix(fs[0].File, "extra.json") {
		t.Fatalf("stray file: %v %v", fs, err)
	}
}

func TestLintTreeFindsFixtureDirectoriesAndNeedsTheirManifest(t *testing.T) {
	root := t.TempDir()
	if fs, n, err := LintTree(root); err != nil || n != 0 || len(fs) != 0 {
		t.Fatalf("empty tree: %v %d %v", fs, n, err)
	}
	set := filepath.Join(root, "testdata", "backend", "v0.0.0", "fixtures")
	if err := record(t).Write(set); err != nil {
		t.Fatal(err)
	}
	if fs, n, err := LintTree(root); err != nil || n != 1 || len(fs) != 0 {
		t.Fatalf("clean tree: %v %d %v", fs, n, err)
	}
	if err := os.WriteFile(filepath.Join(set, "stray.txt"), []byte("mail grace.real@somewhere.test"), 0o644); err != nil {
		t.Fatal(err)
	}
	if fs, _, err := LintTree(root); err != nil || len(fs) != 1 {
		t.Fatalf("planted: %v %v", fs, err)
	}
	if err := os.Remove(filepath.Join(set, "manifest.json")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LintTree(root); err == nil {
		t.Error("a fixtures directory without a manifest passed")
	}
}
