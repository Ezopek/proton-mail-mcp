package server_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ezopek/proton-mail-mcp/internal/backendenv"
	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/server"
)

func environ() []string { return os.Environ() }

func connectWith(t *testing.T, cfg server.Config) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.New(cfg).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// The backend the server starts sees the private configuration directory and no
// PROTON_* variable of the server's own environment.
func TestTheBackendRunsInThePrivateEnvironment(t *testing.T) {
	t.Setenv("PROTON_PROFILE", "someone-else")
	home := t.TempDir()
	argv := argvOf(t, func(b protoncmd.Builder) ([]string, error) { return b.Addresses(), nil })
	f := fakebackend.New(t, fakebackend.Run{Argv: argv, Stdout: "[]"})
	env := backendenv.Env(runtime.GOOS, append([]string{"PROTON_PROFILE=someone-else"}, environ()...), home)
	cs := connectWith(t, server.Config{Exe: f.Exe, Profile: "test", DownloadDir: t.TempDir(), Env: env})
	call(t, cs, "list_addresses", nil)
	calls := f.Calls(t)
	if len(calls) != 1 {
		t.Fatalf("%d runs, want 1", len(calls))
	}
	c := calls[0]
	if c.ProtonProfile != "" || slices.ContainsFunc(c.EnvNames, func(k string) bool { return strings.HasPrefix(k, "PROTON_") }) {
		t.Errorf("the backend saw PROTON_* variables: %v", c.EnvNames)
	}
	if runtime.GOOS == "windows" {
		if c.AppData != home {
			t.Errorf("APPDATA = %q, want %q", c.AppData, home)
		}
	} else if c.XDGConfigHome != home || c.Home != home {
		t.Errorf("XDG_CONFIG_HOME = %q, HOME = %q, want both %q", c.XDGConfigHome, c.Home, home)
	}
}

// "Not signed in" names the login command for the profile and the state directory.
func TestNotSignedInNamesTheLoginCommandAndTheStateDirectory(t *testing.T) {
	list := argvOf(t, func(b protoncmd.Builder) ([]string, error) { return b.List(protoncmd.ListFilter{}) })
	f := fakebackend.New(t, fakebackend.Run{Argv: list, Stderr: "Error: no session\n", Exit: 2})
	state := filepath.Join(t.TempDir(), "with space")
	q := "'"
	if runtime.GOOS == "windows" {
		q = `"`
	}
	cs := connectWith(t, server.Config{Exe: f.Exe, Profile: "work", DownloadDir: t.TempDir(), StateDir: state})
	wantError(t, cs, "list_messages", nil, "proton-mail-mcp login --profile "+q+"work"+q+" --state-dir "+q+state+q)
}
