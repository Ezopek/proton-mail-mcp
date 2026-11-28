package protoncmd

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/backendlock"
)

// recordedDir is where scripts/capture-help.sh put the texts of the pinned
// version. It is named by the lock, so moving the pin without recording the new
// version fails here.
func recordedDir(t *testing.T) string {
	t.Helper()
	lock, err := backendlock.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join("..", "..", "testdata", "backend", lock.Tag)
}

func recorded(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(recordedDir(t), name))
	if err != nil {
		t.Fatalf("%v (scripts/capture-help.sh records it)", err)
	}
	return string(b)
}

func hasFlag(help, name string) bool {
	return regexp.MustCompile(`(?m)(^|[\s,])` + regexp.QuoteMeta(name) + `([\s,]|$)`).MatchString(help)
}

func TestTheRecordedTextsAreOfThePinnedVersion(t *testing.T) {
	lock, _ := backendlock.Embedded()
	if v := recorded(t, "version.txt"); !strings.HasPrefix(v, "Version:   "+lock.Version+"\n") {
		t.Errorf("version.txt is %q, the lock pins %s", v, lock.Version)
	}
}

func TestEveryFlagTheBuilderEmitsIsInTheRecordedHelp(t *testing.T) {
	root := recorded(t, "root.txt")
	for name, argv := range every(t, Builder{Profile: "p"}) {
		help := recorded(t, strings.Join(Paths()[name], ".")+".txt")
		flags := Flags(argv)
		if len(flags) < 5 {
			t.Fatalf("%s: only %q were found", name, flags)
		}
		for _, f := range flags {
			if !hasFlag(help, f) && !hasFlag(root, f) {
				t.Errorf("%s: %s is in neither the help of the command nor the global flags of the pinned version", name, f)
			}
		}
	}
}

func TestTheFlagCheckCanFail(t *testing.T) {
	root, get := recorded(t, "root.txt"), recorded(t, "mail.messages.get.txt")
	for _, c := range []struct {
		help, flag string
		want       bool
	}{
		{root, "--dry-run", true}, {root, "--output", true}, {get, "--body-only", true}, {get, "--render", true},
		{get, "--dry-run", false}, {root, "--body-only", false}, {root, "--no-such-flag", false}, {root, "--out", false}, {get, "--render=text", false},
	} {
		if got := hasFlag(c.help, c.flag); got != c.want {
			t.Errorf("hasFlag(%q) = %v, want %v", c.flag, got, c.want)
		}
	}
}

// Every command of the map has its help recorded, and nothing else is recorded
// there, so a command added to the map without a capture is noticed.
func TestTheRecordedHelpIsExactlyTheCommandMapPlusTheRootAndTheVersion(t *testing.T) {
	want := map[string]bool{"version.txt": true, "root.txt": true}
	for _, p := range Paths() {
		want[strings.Join(p, ".")+".txt"] = true
	}
	entries, err := os.ReadDir(recordedDir(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !want[e.Name()] {
			t.Errorf("%s is recorded but no command of the map has it", e.Name())
		}
		delete(want, e.Name())
	}
	for n := range want {
		t.Errorf("%s is not recorded", n)
	}
}

// --no-signature is on the recorded help of the two commands that save a draft with
// it, as well as on that of drafts update, which the check above covers.
func TestNoSignatureIsInTheRecordedHelpOfTheTwoDraftSaves(t *testing.T) {
	b := Builder{Profile: "p"}
	create, err := b.DraftCreate(SendSpec{To: []string{"a@example.test"}, Subject: "s", Body: "b", NoSignature: true})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := b.ReplyDraft(refID, ReplySpec{Body: "b", NoSignature: true})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[Name]Command{DraftsCreate: create, MessagesReplyDraft: reply} {
		help := recorded(t, strings.Join(Paths()[name], ".")+".txt")
		if !slices.Contains(Flags(c.Argv), "--no-signature") {
			t.Errorf("%s: no --no-signature in %q", name, c.Argv)
		}
		for _, f := range Flags(c.Argv) {
			if !hasFlag(help, f) && !hasFlag(recorded(t, "root.txt"), f) {
				t.Errorf("%s: %s is in neither the help of the command nor the global flags", name, f)
			}
		}
	}
}
