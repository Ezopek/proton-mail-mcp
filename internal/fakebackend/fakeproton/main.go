// Command fakeproton stands in for the pinned proton executable in tests. It
// is built from Go, so it is a real executable the code under test starts with
// an argument list and no shell, as it starts the real one. It never touches the
// network and never reads a credential.
//
// What it does is chosen by files next to it, named after its own path:
//
//	<exe>.fixtures  the directory of a fixture set (manifest.json and its
//	                outputs). Every command except "version" is answered from the
//	                manifest: the stored stdout, stderr and exit status for that
//	                argument list (the volatile flags --profile, --config,
//	                --dest-dir and --attach do not count), or exit 67 when nothing is stored
//	                for it.
//	<exe>.version   the version "version" reports (default 5.10.1).
//
// Every start appends one JSON line to <exe>.log with the argument list, the
// standard input (read in full when it is a pipe or a file, so a start whose
// writer never closes it waits, as the real executable does), the working
// directory, the names of the environment variables and the values of HOME and
// PROTON_API_URL, so a test can assert exactly what it was asked and where.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Ezopek/proton-mail-mcp/internal/fixtures"
)

// Exit statuses of the fake itself; the real executable uses 0 to 8 and 130.
const (
	exitBadFixtures = 66
	exitNotRecorded = 67
	exitNoFixtures  = 68
)

func main() {
	exe, _ := os.Executable()
	cwd, _ := os.Getwd()
	args := os.Args[1:]
	var names []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		names = append(names, name)
	}
	sort.Strings(names)
	record(exe, map[string]any{"argv": args, "stdin": stdin(), "cwd": cwd, "env_names": names, "home": os.Getenv("HOME"), "proton_api_url": os.Getenv("PROTON_API_URL"), "xdg_config_home": os.Getenv("XDG_CONFIG_HOME"), "appdata": os.Getenv("APPDATA"), "proton_profile": os.Getenv("PROTON_PROFILE")})
	if len(args) == 1 && args[0] == "version" {
		fmt.Printf("Version:   %s\nGo:        go1.27.5\nPlatform:  test/fake\nRevision:  000000000000\n", read(exe+".version", "5.10.1"))
		return
	}
	dir := read(exe+".fixtures", "")
	if dir == "" {
		fmt.Fprintln(os.Stderr, "fake: no fixture set is configured")
		os.Exit(exitNoFixtures)
	}
	set, err := fixtures.Load(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake: the fixture set cannot be read:", err)
		os.Exit(exitBadFixtures)
	}
	res, ok := set.Lookup(args)
	if !ok {
		fmt.Fprintf(os.Stderr, "fake: nothing recorded for %q\n", fixtures.Normalize(args))
		os.Exit(exitNotRecorded)
	}
	writeDownload(args, res.Stdout)
	_, _ = os.Stdout.Write(res.Stdout)
	_, _ = os.Stderr.Write(res.Stderr)
	os.Exit(res.Exit)
}

// writeDownload stands in for the file a real "attachments download" writes: when
// the argument list has --dest-dir=DIR and the stored stdout names a plain local
// file, that file is created in DIR the way the real backend creates one, with the
// permissions of a new file (0644), unless it exists.
func writeDownload(args []string, stdout []byte) {
	var dir string
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, "--dest-dir="); ok {
			dir = v
		}
	}
	var out struct {
		Name string `json:"name"`
	}
	if dir == "" || json.Unmarshal(stdout, &out) != nil || out.Name == "" || !filepath.IsLocal(out.Name) || out.Name != filepath.Base(out.Name) {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, out.Name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666) // #nosec G302 G304 G703 -- test fake: writes where the test told it to
	if err != nil {
		return
	}
	_, _ = f.WriteString("synthetic")
	_ = f.Close()
	_ = os.Chmod(f.Name(), 0o644) // #nosec G302 G703 -- test fake. What the usual umask (022) gives a new file; Windows ignores it
}

// stdin is everything the process was given on standard input. A terminal or a
// null device (which is what a start with no input gets) is not read.
func stdin() string {
	if fi, err := os.Stdin.Stat(); err != nil || fi.Mode()&os.ModeCharDevice != 0 {
		return ""
	}
	b, _ := io.ReadAll(os.Stdin)
	return string(b)
}

func read(path, def string) string {
	b, err := os.ReadFile(path) // #nosec G304 -- test fake: reads a file next to the fake executable, in a test temp directory
	if err != nil {
		return def
	}
	return strings.TrimSpace(string(b))
}

func record(exe string, fields map[string]any) {
	f, err := os.OpenFile(exe+".log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644) // #nosec G302 G304 -- test fake: a log file next to the fake executable, in a test temp directory
	if err != nil {
		return
	}
	line, _ := json.Marshal(fields)
	_, _ = f.Write(append(line, '\n'))
	_ = f.Close()
}
