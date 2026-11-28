package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/backendlock"
	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
)

func cli(t *testing.T, lock *backendlock.Lock, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(context.Background(), args, &out, &errOut, lock)
	return code, out.String(), errOut.String()
}

func TestListCommandsPrintsTheCommandMapOnePathPerLine(t *testing.T) {
	code, out, _ := cli(t, nil, "--list-commands")
	want := "mail drafts create\nmail drafts send\nmail drafts update\nmail messages attachments download\nmail messages get\nmail messages label\nmail messages list\nmail messages mark read\nmail messages mark unread\n" +
		"mail messages move\nmail messages reply\nmail messages send\nmail messages trash\nmail messages unlabel\n" +
		"mail settings addresses list\nmail settings filters apply\nmail settings filters create\nmail settings filters disable\nmail settings filters enable\n" +
		"mail settings filters get\nmail settings filters list\nmail settings filters reorder\nmail settings filters update\n" +
		"mail settings folders list\nmail settings labels list\n"
	if code != 0 || out != want {
		t.Errorf("exit %d, output %q, want %q", code, out, want)
	}
}

func TestUsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"no profile":              {},
		"an unknown flag":         {"--nope", "p"},
		"two profiles":            {"p", "q"},
		"an offline profile":      {"--offline", "p"},
		"a flag with no argument": {"p", "--out"},
	} {
		code, out, errOut := cli(t, nil, args...)
		if code != 2 || out != "" || !strings.Contains(errOut, "usage: fixturerecord") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, out, errOut)
		}
	}
}

func TestTheProfileMayStandBeforeOrAfterTheFlags(t *testing.T) {
	tmp := t.TempDir()
	runs := mailbox(t, protoncmd.Builder{Profile: "p"}, tmp)
	f := fakebackend.New(t, runs...)
	for _, args := range [][]string{
		{"--backend", f.Exe, "--out", filepath.Join(t.TempDir(), "a"), "p"},
		{"p", "--backend", f.Exe, "--out", filepath.Join(t.TempDir(), "b")},
	} {
		code, out, errOut := cli(t, nil, args...)
		if code != 0 || !strings.Contains(out, "leak lint is clean") {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

func TestAFailureIsExitOneAndTheLockIsChecked(t *testing.T) {
	f := fakebackend.New(t)
	lock, err := backendlock.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out")
	code, stdout, errOut := cli(t, lock, "--backend", f.Exe, "--out", out, "p")
	if code != 1 || stdout != "" || !strings.Contains(errOut, "the lock says") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, errOut)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("something was written: %v", err)
	}
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("the backend ran: %v", calls)
	}
}

func TestOfflineNeedsNoProfile(t *testing.T) {
	f := fakebackend.New(t, offlineRuns(protoncmd.Builder{}, os.TempDir())...)
	code, out, errOut := cli(t, nil, "--offline", "--backend", f.Exe, "--out", filepath.Join(t.TempDir(), "o"))
	if code != 0 || !strings.Contains(out, "leak lint is clean") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}
