package backendenv

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func getter(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestStateDir(t *testing.T) {
	for _, c := range []struct {
		name, goos, flag string
		env              map[string]string
		want, err        string
	}{
		{"linux flag wins", "linux", "/srv/state", map[string]string{"XDG_STATE_HOME": "/x", "HOME": "/h"}, "/srv/state", ""},
		{"linux relative flag", "linux", "rel/state", map[string]string{"HOME": "/h"}, "", "--state-dir"},
		{"linux xdg", "linux", "", map[string]string{"XDG_STATE_HOME": "/x/state", "HOME": "/h"}, "/x/state/proton-mail-mcp", ""},
		{"linux relative xdg is ignored", "linux", "", map[string]string{"XDG_STATE_HOME": "x", "HOME": "/h"}, "/h/.local/state/proton-mail-mcp", ""},
		{"linux home", "linux", "", map[string]string{"HOME": "/h"}, "/h/.local/state/proton-mail-mcp", ""},
		{"linux no home", "linux", "", map[string]string{}, "", "HOME"},
		{"linux relative home", "linux", "", map[string]string{"HOME": "h"}, "", "HOME"},
		{"windows localappdata", "windows", "", map[string]string{"LOCALAPPDATA": `C:\Users\u\AppData\Local`, "XDG_STATE_HOME": "/x"}, `C:\Users\u\AppData\Local\proton-mail-mcp`, ""},
		{"windows no localappdata", "windows", "", map[string]string{"HOME": `C:\h`}, "", "LOCALAPPDATA"},
		{"windows relative localappdata", "windows", "", map[string]string{"LOCALAPPDATA": `Local`}, "", "LOCALAPPDATA"},
		{"windows flag", "windows", `D:\state`, map[string]string{}, `D:\state`, ""},
		{"windows relative flag", "windows", `state`, map[string]string{"LOCALAPPDATA": `C:\L`}, "", "--state-dir"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := StateDir(c.goos, getter(c.env), c.flag)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("error = %v, want one naming %q", err, c.err)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("StateDir = %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

func TestEnv(t *testing.T) {
	for _, c := range []struct {
		name, goos string
		environ    []string
		want       []string
	}{
		{"linux", "linux",
			[]string{"PATH=/bin", "HOME=/real", "XDG_CONFIG_HOME=/real/c", "PROTON_PROFILE=x", "PROTON_API_URL=u", "XDG_STATE_HOME=/s", "APPDATA=kept", "LANG=C"},
			[]string{"PATH=/bin", "XDG_STATE_HOME=/s", "APPDATA=kept", "LANG=C", "HOME=/priv", "XDG_CONFIG_HOME=/priv"}},
		{"windows", "windows",
			[]string{`Path=C:\w`, `AppData=C:\real`, "APPDATA=C:\\also", "Proton_Profile=x", "PROTON_API_URL=u", `LOCALAPPDATA=C:\L`, "HOME=kept", "xdg_config_home=kept"},
			[]string{`Path=C:\w`, `LOCALAPPDATA=C:\L`, "HOME=kept", "xdg_config_home=kept", `APPDATA=C:\priv`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := "/priv"
			if c.goos == "windows" {
				home = `C:\priv`
			}
			if got := Env(c.goos, c.environ, home); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("Env = %v\nwant  %v", got, c.want)
			}
		})
	}
}

func TestPrepare(t *testing.T) {
	home := filepath.Join(t.TempDir(), "a", "backend-home")
	if err := Prepare(home); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(home)
	if err != nil || !fi.IsDir() {
		t.Fatalf("stat: %v", err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o700 {
		t.Errorf("mode = %v, want 0700", fi.Mode().Perm())
	}
	// An existing directory is left alone.
	if runtime.GOOS != "windows" {
		if err := os.Chmod(home, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := Prepare(home); err != nil {
			t.Fatal(err)
		}
		if fi, _ := os.Stat(home); fi.Mode().Perm() != 0o750 {
			t.Errorf("an existing directory was changed to %v", fi.Mode().Perm())
		}
	}
}
