package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/backendenv"
	"github.com/Ezopek/proton-mail-mcp/internal/backendlock"
	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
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

func TestLoginAndLogoutRunTheBackendWithTheSameEnvironment(t *testing.T) {
	for _, which := range []string{"login", "logout"} {
		t.Run(which, func(t *testing.T) {
			state := t.TempDir()
			f := fakebackend.New(t,
				fakebackend.Run{Argv: []string{"account", which, "--profile=p"}, Stdout: "out-text\n", Stderr: "err-text\n", Exit: 7},
			)
			var stdout, stderr bytes.Buffer
			err := signInOut(which, []string{"--profile", "p", "--state-dir", state}, f.Exe, strings.NewReader("secret typed\n"), &stdout, &stderr)
			var ee *exitError
			if !errors.As(err, &ee) || ee.code != 7 {
				t.Fatalf("error = %v, want the backend's exit code 7", err)
			}
			if stdout.String() != "out-text\n" || !strings.Contains(stderr.String(), "err-text\n") {
				t.Errorf("streams not passed through: stdout %q stderr %q", stdout.String(), stderr.String())
			}
			calls := f.Calls(t)
			if len(calls) != 1 || !slices.Equal(calls[0].Argv, []string{"account", which, "--profile=p"}) || calls[0].Stdin != "secret typed\n" {
				t.Fatalf("calls = %+v", calls)
			}
			home := backendenv.Home(runtime.GOOS, state)
			if runtime.GOOS == "windows" {
				if calls[0].AppData != home {
					t.Errorf("APPDATA = %q, want %q", calls[0].AppData, home)
				}
			} else if calls[0].Home != home || calls[0].XDGConfigHome != home {
				t.Errorf("HOME %q XDG_CONFIG_HOME %q, want %q", calls[0].Home, calls[0].XDGConfigHome, home)
			}
			if fi, err := os.Stat(home); err != nil || !fi.IsDir() {
				t.Errorf("the backend home was not created: %v", err)
			}
			// No profile: no flag.
			_ = signInOut(which, []string{"--state-dir", state}, f.Exe, strings.NewReader(""), io.Discard, io.Discard)
			if calls := f.Calls(t); len(calls) != 2 || !slices.Equal(calls[1].Argv, []string{"account", which}) {
				t.Errorf("calls without a profile = %+v", calls)
			}
		})
	}
}

func TestLoginRefusesWhatItDoesNotTake(t *testing.T) {
	f := fakebackend.New(t)
	for _, args := range [][]string{{"--password", "x"}, {"extra"}, {"--download-dir", "/x"}, {"--state-dir", "relative"}, {"--state-dir", ""}} {
		if err := signInOut("login", args, f.Exe, strings.NewReader(""), io.Discard, io.Discard); err == nil {
			t.Errorf("login %v was accepted", args)
		}
	}
	if len(f.Calls(t)) != 0 {
		t.Error("the backend was started for a refused invocation")
	}
}

func TestRunRefusesARelativeStateDirAndANoHome(t *testing.T) {
	if err := run(context.Background(), []string{"--state-dir=rel", "--download-dir=" + t.TempDir()}); err == nil || !strings.Contains(err.Error(), "--state-dir") {
		t.Errorf("relative --state-dir: %v", err)
	}
	if err := run(context.Background(), []string{"--state-dir=", "--download-dir=" + t.TempDir()}); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("empty --state-dir: %v", err)
	}
	if runtime.GOOS != "windows" {
		t.Setenv("XDG_STATE_HOME", "")
		t.Setenv("HOME", "")
		if err := run(context.Background(), []string{"--download-dir=" + t.TempDir()}); err == nil || !strings.Contains(err.Error(), "HOME") {
			t.Errorf("no HOME: %v", err)
		}
	}
}

// With the real pinned backend and a temporary HOME, nothing is left in that
// HOME outside the state directory. It needs backend/proton (go run
// ./tools/backendfetch --target .) and is skipped without it.
func TestTheRealBackendLeavesNothingInHomeOutsideTheStateDirectory(t *testing.T) {
	exe := filepath.Join("..", "..", "backend", backendName(runtime.GOOS))
	exe, err := filepath.Abs(exe)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(exe); err != nil {
		t.Skip("the pinned backend is not fetched")
	}
	lock, err := backendlock.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.VerifyFile("", exe); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "ownconfig"))
	t.Setenv("PROTON_PROFILE", "other")
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "local"))
	t.Setenv("APPDATA", filepath.Join(home, "roaming"))
	state, backendHome, env, err := stateEnv("")
	if err != nil {
		t.Fatal(err)
	}
	if err := backendenv.Prepare(backendHome); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "mail", "messages", "list", "--profile=nosuch", "--output=json", "--no-input=true", "--no-log=true") // #nosec G204 -- the pinned backend and fixed arguments
	cmd.Env = env
	cmd.Dir = t.TempDir()
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 2 { // not signed in
		t.Fatalf("the backend did not run as expected: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(backendHome, "proton-cli")); err != nil && runtime.GOOS == "linux" {
		t.Errorf("the backend wrote nothing under its private home: %v", err)
	}
	var outside []string
	_ = filepath.WalkDir(home, func(p string, d os.DirEntry, err error) error {
		if err == nil && p != home && !strings.HasPrefix(p, state) && !strings.HasPrefix(state, p) {
			outside = append(outside, p)
		}
		return nil
	})
	if len(outside) != 0 {
		t.Errorf("the backend left %v in HOME outside %s", outside, state)
	}
}
