// Package backendenv decides where the bundled backend keeps its configuration
// and session, and builds the environment it runs in. The backend derives its
// directory from HOME, XDG_CONFIG_HOME (Unix) or APPDATA (Windows); this
// package points those at a directory of this program, so that no other proton
// install and none of the user's settings can change the backend or its session.
package backendenv

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// dirName is the name of this program's directory inside the platform's state
// directory.
const dirName = "proton-mail-mcp"

// isAbs says whether p is an absolute path on goos. It is filepath.IsAbs for
// the running system and a plain rule for the other, so a table test can cover
// both.
func isAbs(goos, p string) bool {
	if goos == "windows" {
		return len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') || strings.HasPrefix(p, `\\`)
	}
	return strings.HasPrefix(p, "/")
}

// join joins with the separator of goos.
func join(goos string, elem ...string) string {
	sep := "/"
	if goos == "windows" {
		sep = `\`
	}
	return strings.Join(elem, sep)
}

// StateDir returns the state directory: flag when given (it must be absolute);
// otherwise $XDG_STATE_HOME/proton-mail-mcp when XDG_STATE_HOME is absolute,
// else ~/.local/state/proton-mail-mcp on Unix and %LOCALAPPDATA%\proton-mail-mcp
// on Windows.
func StateDir(goos string, getenv func(string) string, flag string) (string, error) {
	if flag != "" {
		if !isAbs(goos, flag) {
			return "", fmt.Errorf("--state-dir %q is not an absolute path", flag)
		}
		return flag, nil
	}
	if goos == "windows" {
		v := getenv("LOCALAPPDATA")
		if !isAbs(goos, v) {
			return "", errors.New("LOCALAPPDATA is missing or not an absolute path, so there is no place for the state directory; set it or pass --state-dir")
		}
		return join(goos, strings.TrimRight(v, `\/`), dirName), nil
	}
	if v := getenv("XDG_STATE_HOME"); isAbs(goos, v) {
		return join(goos, strings.TrimRight(v, "/"), dirName), nil
	}
	v := getenv("HOME")
	if !isAbs(goos, v) {
		return "", errors.New("HOME is missing or not an absolute path, so there is no place for the state directory; set it or pass --state-dir")
	}
	return join(goos, strings.TrimRight(v, "/"), ".local", "state", dirName), nil
}

// Home is the backend's private home inside state.
func Home(goos, state string) string { return join(goos, state, "backend-home") }

// Env returns the environment of a backend run: environ (KEY=VALUE entries) with
// every PROTON_* variable and the keys the backend derives its directory from
// removed, and those keys set to home. Unix: HOME and XDG_CONFIG_HOME. Windows:
// APPDATA. On Windows keys match case-insensitively.
func Env(goos string, environ []string, home string) []string {
	replaced := []string{"HOME", "XDG_CONFIG_HOME"}
	if goos == "windows" {
		replaced = []string{"APPDATA"}
	}
	out := make([]string, 0, len(environ)+len(replaced))
	for _, kv := range environ {
		key, _, _ := strings.Cut(kv, "=")
		if goos == "windows" {
			key = strings.ToUpper(key)
		}
		if strings.HasPrefix(key, "PROTON_") || contains(replaced, key) {
			continue
		}
		out = append(out, kv)
	}
	for _, k := range replaced {
		out = append(out, k+"="+home)
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Prepare creates the backend's home with mode 0700 when it is missing; an
// existing directory is left as it is.
func Prepare(home string) error {
	if _, err := os.Stat(home); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Clean(home), 0o700); err != nil {
		return fmt.Errorf("cannot create the backend directory: %w", err)
	}
	return nil
}
