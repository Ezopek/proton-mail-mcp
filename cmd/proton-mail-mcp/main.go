// Command proton-mail-mcp is a stdio MCP server for Proton Mail. It runs the
// pinned proton executable, which it expects at backend/proton next to its own
// executable (go run ./tools/backendfetch --target . puts it there), and checks
// it against backend.lock.json before it serves anything.
//
//	proton-mail-mcp [--profile NAME] [--download-dir DIR] [--state-dir DIR]
//	proton-mail-mcp login  [--profile NAME] [--state-dir DIR]
//	proton-mail-mcp logout [--profile NAME] [--state-dir DIR]
//
// The backend runs with its own configuration and session directory, inside the
// state directory (see internal/backendenv); login and logout run the backend's
// account login and account logout in that same environment, in the terminal.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ezopek/proton-mail-mcp/internal/backendenv"
	"github.com/Ezopek/proton-mail-mcp/internal/backendlock"
	"github.com/Ezopek/proton-mail-mcp/internal/server"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := run(ctx, os.Args[1:])
	var ee *exitError
	if errors.As(err, &ee) {
		os.Exit(ee.code)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "proton-mail-mcp: %v\n", err)
		os.Exit(1)
	}
}

// exitError is a backend run of login or logout that ended with a nonzero
// status; main exits with the same status and prints nothing more.
type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("the backend exited with status %d", e.code) }

// checkStateFlag refuses a --state-dir that was given with an empty value: it
// would otherwise read as omitted and select the default directory.
func checkStateFlag(fs *flag.FlagSet, value string) error {
	given := false
	fs.Visit(func(f *flag.Flag) { given = given || f.Name == "state-dir" })
	if given && value == "" {
		return errors.New("--state-dir is empty; give an absolute path or leave the flag out")
	}
	return nil
}

// stateEnv resolves the state directory (flag is --state-dir) and returns it
// with the backend's home inside it and the backend's environment.
func stateEnv(flag string) (state, home string, env []string, err error) {
	state, err = backendenv.StateDir(runtime.GOOS, os.Getenv, flag)
	if err != nil {
		return "", "", nil, err
	}
	home = backendenv.Home(runtime.GOOS, state)
	return state, home, backendenv.Env(runtime.GOOS, os.Environ(), home), nil
}

func run(ctx context.Context, args []string) error {
	if len(args) > 0 && (args[0] == "login" || args[0] == "logout") {
		exe, err := backend()
		if err != nil {
			return err
		}
		return signInOut(args[0], args[1:], exe, os.Stdin, os.Stdout, os.Stderr)
	}
	fs := flag.NewFlagSet("proton-mail-mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	profile := fs.String("profile", "", "profile of the signed-in account (default: the backend's own default)")
	dir := fs.String("download-dir", "", "absolute path of the directory attachments are saved to (default: ~/Downloads/proton-mail-mcp)")
	stateFlag := fs.String("state-dir", "", "absolute path of the directory that holds the backend's own configuration and session (default: under XDG_STATE_HOME, or ~/.local/state; LOCALAPPDATA on Windows)")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w\nusage: proton-mail-mcp [--profile NAME] [--download-dir DIR] [--state-dir DIR]", err)
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if *dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("no --download-dir given and no home directory: %w", err)
		}
		*dir = filepath.Join(home, "Downloads", "proton-mail-mcp")
	}
	resolved, err := server.ResolveDir(*dir)
	if err != nil {
		return err
	}
	if err := checkStateFlag(fs, *stateFlag); err != nil {
		return err
	}
	state, home, env, err := stateEnv(*stateFlag)
	if err != nil {
		return err
	}
	exe, err := backend()
	if err != nil {
		return err
	}
	if err := backendenv.Prepare(home); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "proton-mail-mcp: state directory %s\n", state)
	return server.New(server.Config{Exe: exe, Profile: *profile, DownloadDir: resolved, Env: env, StateDir: state}).Run(ctx, &mcp.StdioTransport{})
}

// signInOut runs "account login" or "account logout" of the backend at exe, in
// the backend environment of the state directory, with the given streams passed
// straight through. This program never reads what the user types. A nonzero
// status of the backend is returned as an exitError.
func signInOut(which string, args []string, exe string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(which, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	profile := fs.String("profile", "", "")
	stateFlag := fs.String("state-dir", "", "")
	usage := "usage: proton-mail-mcp " + which + " [--profile NAME] [--state-dir DIR]"
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w\n%s", err, usage)
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q\n%s", fs.Arg(0), usage)
	}
	if err := checkStateFlag(fs, *stateFlag); err != nil {
		return err
	}
	state, home, env, err := stateEnv(*stateFlag)
	if err != nil {
		return err
	}
	if err := backendenv.Prepare(home); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stderr, "proton-mail-mcp: state directory %s\n", state)
	argv := []string{"account", which}
	if *profile != "" {
		argv = append(argv, "--profile="+*profile)
	}
	// No context: a Ctrl-C in the terminal reaches the backend itself, and this
	// program waits for it to end.
	cmd := exec.Command(exe, argv...) // #nosec G204 G702 -- the backend executable verified against the lock; fixed arguments and no shell
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = env, stdin, stdout, stderr
	err = cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return &exitError{code: ee.ExitCode()}
	}
	if err != nil {
		return fmt.Errorf("cannot run the backend: %w", err)
	}
	return nil
}

// backendName is the file name of the locked executable under backend/: the
// lock's member for the platform (proton.exe on Windows).
func backendName(goos string) string {
	if goos == "windows" {
		return "proton.exe"
	}
	return "proton"
}

// backendPath is where the locked executable lives: backend/<member> in the
// directory of the program at self.
func backendPath(self, goos string) string {
	return filepath.Join(filepath.Dir(self), "backend", backendName(goos))
}

// backend returns the path of the locked proton executable after checking its
// hash against the lock.
func backend() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return "", err
	}
	exe := backendPath(self, runtime.GOOS)
	lock, err := backendlock.Embedded()
	if err != nil {
		return "", err
	}
	if err := lock.VerifyFile("", exe); err != nil {
		return "", fmt.Errorf("%w (run: go run ./tools/backendfetch --target <directory of this program>)", err)
	}
	return exe, nil
}
