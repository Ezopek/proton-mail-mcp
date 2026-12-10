// Package fakebackend is the test backend: a fake proton executable that
// replays stdout, stderr and an exit status from a manifest, keyed by argument
// list, and records every argument list it receives, so that a test can assert
// the exact arguments the code under test passed.
package fakebackend

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/fixtures"
)

// Run is one stored answer: what the fake prints and returns when it is
// started with Argv. The volatile flags of Argv (see fixtures.Normalize) are
// left out of the key.
type Run struct {
	Argv   []string
	Stdout string
	Stderr string
	Exit   int
}

// Fake is a built fake executable and the fixture set it answers from.
type Fake struct {
	// Exe is the path of the fake executable.
	Exe string
}

// New builds the fake into a temporary directory and gives it the stored
// answers. The fixture set it writes is a plain manifest: synthetic answers are
// not scrubbed, so a test may use any text.
func New(t *testing.T, runs ...Run) *Fake {
	t.Helper()
	exe := build(t)
	set := filepath.Join(filepath.Dir(exe), "set")
	if err := writeSet(set, runs); err != nil {
		t.Fatal(err)
	}
	return point(t, exe, set)
}

// NewFromSet builds the fake and makes it answer from the committed fixture
// set in dir (a directory with a manifest.json), for example a recording.
func NewFromSet(t *testing.T, dir string) *Fake {
	t.Helper()
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	return point(t, build(t), abs)
}

func build(t *testing.T) string {
	t.Helper()
	name := "proton"
	if runtime.GOOS == "windows" {
		name += ".exe" // Windows starts only a file with an executable extension
	}
	exe := filepath.Join(t.TempDir(), name)
	cmd := exec.Command("go", "build", "-o", exe, "github.com/Ezopek/proton-mail-mcp/internal/fakebackend/fakeproton") // #nosec G204 -- test helper: runs the go tool with fixed arguments to build the fake backend
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the fake backend: %v\n%s", err, out)
	}
	return exe
}

// Answer replaces the stored answers of a fake made by New, so that one built
// executable can give another answer to the same argument list.
func (f *Fake) Answer(t *testing.T, runs ...Run) {
	t.Helper()
	set := filepath.Join(filepath.Dir(f.Exe), "set")
	if err := os.RemoveAll(set); err != nil {
		t.Fatal(err)
	}
	if err := writeSet(set, runs); err != nil {
		t.Fatal(err)
	}
}

func point(t *testing.T, exe, set string) *Fake {
	t.Helper()
	if err := os.WriteFile(exe+".fixtures", []byte(set), 0o644); err != nil { // #nosec G306 -- test helper: a file in a test temp directory
		t.Fatal(err)
	}
	return &Fake{Exe: exe}
}

func writeSet(dir string, runs []Run) error {
	if err := os.MkdirAll(dir, 0o755); err != nil { // #nosec G301 -- test helper: a fixture directory in a test temp directory
		return err
	}
	m := fixtures.Manifest{Schema: fixtures.SchemaVersion, Entries: []fixtures.Entry{}, Placeholders: map[fixtures.Kind][]string{}}
	for i, r := range runs {
		e := fixtures.Entry{Argv: fixtures.Normalize(r.Argv), Exit: r.Exit}
		for name, content := range map[string]*struct {
			dst  *string
			text string
		}{"out": {&e.Stdout, r.Stdout}, "err": {&e.Stderr, r.Stderr}} {
			if content.text == "" {
				continue
			}
			*content.dst = "run" + strconv.Itoa(i) + "." + name
			if err := os.WriteFile(filepath.Join(dir, *content.dst), []byte(content.text), 0o644); err != nil { // #nosec G306 -- test helper: a fixture file in a test temp directory
				return err
			}
		}
		m.Entries = append(m.Entries, e)
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0o644) // #nosec G306 -- test helper: a fixture file in a test temp directory
}

// Call is one start of the fake, as it logged it.
type Call struct {
	Argv         []string `json:"argv"`
	Stdin        string   `json:"stdin"`
	Cwd          string   `json:"cwd"`
	EnvNames     []string `json:"env_names"`
	Home         string   `json:"home"`
	ProtonAPIURL string   `json:"proton_api_url"`
	// XDGConfigHome, AppData and ProtonProfile are the values the fake saw of those
	// variables; Env is every variable it saw, as KEY=VALUE.
	XDGConfigHome string   `json:"xdg_config_home"`
	AppData       string   `json:"appdata"`
	ProtonProfile string   `json:"proton_profile"`
	Env           []string `json:"env"`
}

// Calls returns every start of the fake so far, oldest first.
func (f *Fake) Calls(t *testing.T) []Call {
	t.Helper()
	file, err := os.Open(f.Exe + ".log")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }() // read only
	var calls []Call
	sc := bufio.NewScanner(file)
	for sc.Scan() {
		var c Call
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, c)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return calls
}

// Start runs the fake with argv as the code under test would run the real
// executable: an argument list, no shell, no standard input. It returns what the
// process printed and its exit status.
func (f *Fake) Start(argv ...string) (stdout, stderr []byte, exit int, err error) {
	return f.StartWithStdin(context.Background(), nil, argv...)
}

// StartWithStdin is Start with a standard input. The fake reads it to its end
// before it answers, so a reader that never ends keeps the process waiting until
// ctx is done, and then the exit status is -1, as for the real executable when it
// is killed.
func (f *Fake) StartWithStdin(ctx context.Context, stdin io.Reader, argv ...string) (stdout, stderr []byte, exit int, err error) {
	cmd := exec.CommandContext(ctx, f.Exe, argv...) // #nosec G204 -- test helper: runs the fake backend executable built for the test
	cmd.Stdin = stdin
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ctx.Err() != nil {
			// Windows reports a killed process as status 1; the caller must see -1.
			return out.Bytes(), errOut.Bytes(), -1, nil
		}
		return out.Bytes(), errOut.Bytes(), ee.ExitCode(), nil
	}
	return out.Bytes(), errOut.Bytes(), 0, err
}
