package main

import (
	"context"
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
