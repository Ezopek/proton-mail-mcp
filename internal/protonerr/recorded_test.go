package protonerr_test

import (
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/backendlock"
	"github.com/Ezopek/proton-mail-mcp/internal/fixtures"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/protonerr"
)

// The pinned backend, run with no session, answers every shape of argument list
// the server builds with exit 2 and an "Error:" line. That is an authentication
// error to the model, never an empty result; and that it exits 2 and not 1 shows
// that each shape parses (an unknown flag or a wrong count is exit 1).
func TestTheRecordedNoSessionAnswersAreAuthenticationErrors(t *testing.T) {
	lock, err := backendlock.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	set, err := fixtures.Load(filepath.Join("..", "..", "testdata", "backend", lock.Tag, "nosession", "fixtures"))
	if err != nil {
		t.Fatal(err)
	}
	entries := set.Entries()
	if len(entries) != 30 {
		t.Fatalf("%d recorded shapes, want 30 (the 26 commands, the search, the text read and the two drafts that leave the signature out)", len(entries))
	}
	seen := map[string]bool{}
	for _, argv := range entries {
		res, ok := set.Lookup(argv)
		if !ok || res.Exit != 2 || len(res.Stdout) != 0 {
			t.Fatalf("%q: %+v", argv, res)
		}
		out, err := protonerr.Parse(res.Exit, res.Stdout, res.Stderr)
		var e *protonerr.Error
		if out != nil || !errors.As(err, &e) || e.Kind != protonerr.Auth || e.Line != "You are not signed in." {
			t.Errorf("%q: %v", argv, err)
		}
		// A send that was refused for want of a session is not "outcome unknown".
		if _, err := protonerr.ParseSend(res.Exit, res.Stdout, res.Stderr); !errors.As(err, &e) || e.Kind != protonerr.Auth {
			t.Errorf("%q: as a send: %v", argv, err)
		}
		// Neither is a draft that was refused for want of a session.
		for name, parse := range map[string]func() error{
			"drafts create": func() error { _, err := protonerr.ParseDraftCreated(res.Exit, res.Stdout, res.Stderr); return err },
			"reply --draft": func() error { _, err := protonerr.ParseDraftSaved(res.Exit, res.Stdout, res.Stderr); return err },
			"drafts send":   func() error { _, err := protonerr.ParseSendDraft(res.Exit, res.Stdout, res.Stderr, "id"); return err },
		} {
			if err := parse(); !errors.As(err, &e) || e.Kind != protonerr.Auth {
				t.Errorf("%q: as %s: %v", argv, name, err)
			}
		}
		if !strings.Contains(err.Error(), "proton-mail-mcp login") {
			t.Errorf("%q: the message does not say how to sign in: %v", argv, err)
		}
		for _, p := range protoncmd.Paths() {
			if slices.Equal(argv[:len(p)], p) {
				seen[strings.Join(p, " ")] = true
			}
		}
	}
	want := map[string]bool{}
	for _, p := range protoncmd.Paths() {
		want[strings.Join(p, " ")] = true
	}
	if !maps.Equal(seen, want) {
		t.Errorf("the recorded shapes cover %v, the command map has %v", seen, want)
	}
}
