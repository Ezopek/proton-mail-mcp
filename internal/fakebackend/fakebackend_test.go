package fakebackend_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/protonerr"
)

// Synthetic answers: made up, in the shape the backend prints.
const (
	listJSON = `{"messages":[{"id":"AAAAAAAAAAAAAAAAAAAAAA==","subject":"Synthetic","unread":1}],"count":1,"total":1,"page":0,"page_size":25,"has_more":false}`
	getJSON  = `{"id":"AAAAAAAAAAAAAAAAAAAAAA==","mime_type":"text/plain","body":"hello"}` + "\n" + `{"skipped":"a change that was not made"}`
)

func argv(t *testing.T) (list, get, text, missing, download []string) {
	t.Helper()
	b := protoncmd.Builder{Profile: "stored"}
	list, err := b.List(protoncmd.ListFilter{Folder: "inbox", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	get, _ = b.Get("AAAAAAAAAAAAAAAAAAAAAA==")
	text, _ = b.BodyText("AAAAAAAAAAAAAAAAAAAAAA==")
	missing, _ = b.Get("BBBBBBBBBBBBBBBBBBBBBB==")
	download, _ = b.Download("AAAAAAAAAAAAAAAAAAAAAA==", "CCCCCCCCCCCCCCCCCCCCCC==", "/stored/dir")
	return
}

func TestTheFakeReplaysStdoutStderrAndExitPerArgvAndRecordsEachStart(t *testing.T) {
	list, get, text, missing, download := argv(t)
	f := fakebackend.New(t,
		fakebackend.Run{Argv: list, Stdout: listJSON},
		fakebackend.Run{Argv: get, Stdout: getJSON, Stderr: "note on stderr\n"},
		fakebackend.Run{Argv: text, Stdout: "hello\n"},
		fakebackend.Run{Argv: missing, Stderr: "Error: no such message\n", Exit: 3},
		fakebackend.Run{Argv: download, Stdout: `{"name":"a.txt"}`},
	)
	for _, c := range []struct {
		name   string
		argv   []string
		stdout string
		stderr string
		exit   int
	}{
		{"list", list, listJSON, "", 0},
		{"get", get, getJSON, "note on stderr\n", 0},
		{"text", text, "hello\n", "", 0},
		{"missing", missing, "", "Error: no such message\n", 3},
		{"download", download, `{"name":"a.txt"}`, "", 0},
	} {
		stdout, stderr, exit, err := f.Start(c.argv...)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if string(stdout) != c.stdout || string(stderr) != c.stderr || exit != c.exit {
			t.Errorf("%s: got %q %q %d, want %q %q %d", c.name, stdout, stderr, exit, c.stdout, c.stderr, c.exit)
		}
	}
	calls := f.Calls(t)
	if len(calls) != 5 {
		t.Fatalf("%d calls logged", len(calls))
	}
	for i, c := range [][]string{list, get, text, missing, download} {
		if !slices.Equal(calls[i].Argv, c) {
			t.Errorf("call %d: logged %q, want exactly %q", i, calls[i].Argv, c)
		}
	}
}

func TestAnArgvThatWasNotStoredFailsLoudlyAndIsStillLogged(t *testing.T) {
	list, _, _, _, _ := argv(t)
	f := fakebackend.New(t, fakebackend.Run{Argv: list, Stdout: listJSON})
	other, _ := protoncmd.Builder{Profile: "stored"}.Get("DDDDDDDDDDDDDDDDDDDDDD==")
	stdout, stderr, exit, err := f.Start(other...)
	if err != nil || exit != 67 || len(stdout) != 0 || !strings.Contains(string(stderr), "nothing recorded") {
		t.Fatalf("got %q %q %d %v", stdout, stderr, exit, err)
	}
	if calls := f.Calls(t); len(calls) != 1 || !slices.Equal(calls[0].Argv, other) {
		t.Errorf("calls: %+v", calls)
	}
}

func TestTheVolatileFlagsDoNotCountButNothingElseIsIgnored(t *testing.T) {
	_, _, _, _, download := argv(t)
	f := fakebackend.New(t, fakebackend.Run{Argv: download, Stdout: `{"name":"a.txt"}`})
	other, _ := protoncmd.Builder{Profile: "another"}.Download("AAAAAAAAAAAAAAAAAAAAAA==", "CCCCCCCCCCCCCCCCCCCCCC==", "/elsewhere")
	if _, _, exit, err := f.Start(other...); err != nil || exit != 0 {
		t.Errorf("another profile and directory: exit %d, %v", exit, err)
	}
	force := append(slices.Clone(other[:len(other)-3]), "--force=true", "--", "AAAAAAAAAAAAAAAAAAAAAA==", "CCCCCCCCCCCCCCCCCCCCCC==")
	if _, _, exit, err := f.Start(force...); err != nil || exit != 67 {
		t.Errorf("an added flag must not match: exit %d, %v", exit, err)
	}
}

func TestTheFakeAnswersVersionAndWithoutFixtures(t *testing.T) {
	f := fakebackend.New(t)
	out, _, exit, err := f.Start("version")
	if err != nil || exit != 0 || !strings.Contains(string(out), "Version:   5.10.1") {
		t.Errorf("version: %q %d %v", out, exit, err)
	}
	if err := os.Remove(f.Exe + ".fixtures"); err != nil {
		t.Fatal(err)
	}
	if _, stderr, exit, err := f.Start("mail", "messages", "list"); err != nil || exit != 68 || !strings.Contains(string(stderr), "no fixture set") {
		t.Errorf("no fixtures: %q %d %v", stderr, exit, err)
	}
	if err := os.WriteFile(f.Exe+".fixtures", []byte(t.TempDir()), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, stderr, exit, err := f.Start("mail", "messages", "list"); err != nil || exit != 66 || !strings.Contains(string(stderr), "cannot be read") {
		t.Errorf("a broken set: %q %d %v", stderr, exit, err)
	}
}

// The same path the server takes: the builder makes the argument list, the fake
// answers, protonerr judges the answer.
func TestBuilderFakeAndErrorMappingTogether(t *testing.T) {
	list, get, _, missing, _ := argv(t)
	f := fakebackend.New(t,
		fakebackend.Run{Argv: list, Stdout: listJSON},
		fakebackend.Run{Argv: get, Stdout: getJSON},
		fakebackend.Run{Argv: missing, Stderr: "Error: no such message\n", Exit: 3},
	)
	stdout, stderr, exit, err := f.Start(get...)
	if err != nil {
		t.Fatal(err)
	}
	first, err := protonerr.Parse(exit, stdout, stderr)
	if err != nil || strings.Contains(string(first), "skipped") || !strings.Contains(string(first), `"body":"hello"`) {
		t.Errorf("the first object was expected alone: %q, %v", first, err)
	}
	stdout, stderr, exit, _ = f.Start(missing...)
	if _, err := protonerr.Parse(exit, stdout, stderr); err == nil || !strings.Contains(err.Error(), "no such message") {
		t.Errorf("a missing message must be an error: %v", err)
	}
	// What was asked is what the builder built, with --dry-run on the get.
	for _, c := range f.Calls(t) {
		if c.Argv[2] == "get" && !slices.Contains(c.Argv, "--dry-run=true") {
			t.Errorf("a get without --dry-run reached the backend: %q", c.Argv)
		}
	}
}

func TestTheFakeLogsStandardInputAndASilentWriterIsKilledWithStatusMinusOne(t *testing.T) {
	f := fakebackend.New(t, fakebackend.Run{Argv: []string{"x"}, Stdout: "{}"})
	if _, _, exit, err := f.StartWithStdin(context.Background(), strings.NewReader("line one\nline two\n"), "x"); err != nil || exit != 0 {
		t.Fatalf("exit %d, %v", exit, err)
	}
	if _, _, _, err := f.Start("x"); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	if len(calls) != 2 || calls[0].Stdin != "line one\nline two\n" || calls[1].Stdin != "" {
		t.Errorf("logged stdin: %+v", calls)
	}
	// A pipe nobody closes: the fake waits for the end of its input until it is killed.
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pw.Close(); _ = pr.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _, exit, err := f.StartWithStdin(ctx, pr, "x")
	if err != nil || exit != -1 {
		t.Errorf("a killed run: exit %d, %v", exit, err)
	}
}
