package main

import (
	"context"
	"github.com/Ezopek/proton-mail-mcp/internal/backendlock"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRunRefusesBadInvocationsBeforeServing(t *testing.T) {
	abs := t.TempDir()
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--no-such-flag"}, "usage"},
		{[]string{"extra"}, "unexpected argument"},
		{[]string{"--download-dir=relative/dir"}, "not an absolute path"},
		{[]string{"--download-dir=~/Downloads"}, "not an absolute path"},
		// Absolute directory, but no backend next to the test executable: the lock is checked first.
		{[]string{"--download-dir=" + abs}, "backend"},
	} {
		err := run(context.Background(), c.args)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("run(%v) = %v, want an error with %q", c.args, err, c.want)
		}
	}
}

// The server looks for the member the lock names for its platform.
func TestBackendNameIsTheLockMember(t *testing.T) {
	lock, err := backendlock.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	for goos, key := range map[string]string{"linux": "linux/amd64", "windows": "windows/amd64", "darwin": "darwin/arm64"} {
		if got, want := backendName(goos), lock.Platforms[key].Member; got != want {
			t.Errorf("backendName(%q) = %q, lock member for %s is %q", goos, got, key, want)
		}
	}
}

// The server looks for backend/proton.exe (backend/proton elsewhere) next to
// its own executable, and nowhere else.
func TestBackendPathIsNextToTheExecutable(t *testing.T) {
	dir := t.TempDir()
	for goos, name := range map[string]string{"windows": "proton.exe", "linux": "proton", "darwin": "proton"} {
		want := filepath.Join(dir, "backend", name)
		if got := backendPath(filepath.Join(dir, "proton-mail-mcp"), goos); got != want {
			t.Errorf("backendPath(%s) = %q, want %q", goos, got, want)
		}
	}
}

// backend() uses backendPath: the refusal for a missing backend names the path
// next to the running test executable.
func TestBackendLooksWhereBackendPathSays(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		t.Fatal(err)
	}
	_, err = backend()
	if want := backendPath(self, runtime.GOOS); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("backend() = %v, want an error naming %q", err, want)
	}
}
