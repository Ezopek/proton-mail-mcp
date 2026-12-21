package server_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/server"
)

func skipOnWindows(t *testing.T, reason string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip(reason)
	}
}

func realTemp(t *testing.T) string {
	t.Helper()
	dir, err := server.ResolveDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func files(t *testing.T, text string) []string {
	t.Helper()
	var out struct {
		Files []string `json:"files"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil || out.Files == nil {
		t.Fatalf("not a list of files: %v\n%s", err, text)
	}
	return out.Files
}

func TestDownloadWritesOneAttachmentAtATimeIntoTheFixedDirectory(t *testing.T) {
	f := fakebackend.NewFromSet(t, recordedSet(t))
	dir := filepath.Join(realTemp(t), "downloads")
	cs := connect(t, f, dir)

	// The fake writes the file the recorded answer names, into the --dest-dir it is given.
	got := files(t, ok(t, cs, "download_attachments", map[string]any{"id": "id-2"}))
	if !slices.Equal(got, []string{filepath.Join(dir, "name-8")}) {
		t.Errorf("files = %v", got)
	}
	// By name: the same attachment.
	got = files(t, ok(t, cs, "download_attachments", map[string]any{"id": "id-2", "names": []string{"name-8"}}))
	// An existing file is never replaced: the second download of that name is set beside it.
	second := "name-8 (1)"
	if runtime.GOOS == "windows" {
		second = "name-8" // the backend writes there itself, and names a taken file its own way; the fake does not
	}
	if !slices.Equal(got, []string{filepath.Join(dir, second)}) {
		t.Errorf("files by name = %v", got)
	}

	var downloads int
	for _, c := range f.Calls(t) {
		if c.Argv[2] != "attachments" {
			continue
		}
		downloads++
		if !slices.ContainsFunc(c.Argv, func(a string) bool {
			v, ok := strings.CutPrefix(a, "--dest-dir="+dir)
			return ok && (v == "" || runtime.GOOS != "windows" && strings.HasPrefix(v, string(filepath.Separator)+".staging-"))
		}) {
			t.Errorf("no --dest-dir inside %s in %v", dir, c.Argv)
		}
		for _, a := range c.Argv {
			if a == "--dry-run=true" || a == "--force" || strings.HasPrefix(a, "--dest=") || strings.HasPrefix(a, "--force=") {
				t.Errorf("%s in %v", a, c.Argv)
			}
		}
		if n := len(c.Argv); c.Argv[n-3] != "--" || c.Argv[n-2] != "id-2" || c.Argv[n-1] != "id-12" {
			t.Errorf("positional values of %v", c.Argv)
		}
	}
	if downloads != 2 {
		t.Errorf("%d downloads, want 2", downloads)
	}

	wantError(t, cs, "download_attachments", map[string]any{"id": "id-2", "names": []string{"other"}}, `"other"`)
	wantError(t, cs, "download_attachments", map[string]any{"id": "id-4"}, "no attachment") // a message with none
}

const twoAttachments = `{"mime_type":"text/plain","attachments":[
	{"id":"a1","name":"one.txt","disposition":"attachment"},
	{"id":"a2","name":"logo.png","disposition":"inline"},
	{"id":"a3","name":"two.txt","disposition":"attachment"}]}`

func TestDownloadRefusesANameThatLeavesTheDirectory(t *testing.T) {
	skipOnWindows(t, "creating a symbolic link needs a privilege an ordinary Windows user does not have")
	b := protoncmd.Builder{Profile: "test"}
	get, _ := b.Get("m1")
	dl, _ := b.Download("m1", "a1", "/x")
	one := `{"attachments":[{"id":"a1","name":"n","disposition":"attachment"}]}`

	root := realTemp(t)
	dir := filepath.Join(root, "downloads")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "x")
	if err := os.WriteFile(outside, []byte("not ours"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(dir, "dirlink")); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct{ name, why string }{
		{"../x", "climbs out"},
		{"../downloads/../x", "climbs out, through the directory"},
		{"/etc/passwd", "absolute"},
		{outside, "absolute, an existing file outside"},
		{"dirlink/x", "through a symlinked directory"},
		{".", "the directory itself"},
		{"..", "the parent"},
	} {
		name, _ := json.Marshal(c.name)
		f := fakebackend.New(t,
			fakebackend.Run{Argv: get, Stdout: one},
			fakebackend.Run{Argv: dl, Stdout: `{"name":` + string(name) + `}`},
		)
		cs := connect(t, f, dir)
		text, isErr := call(t, cs, "download_attachments", map[string]any{"id": "m1"})
		if !isErr || !strings.Contains(text, string(name)) {
			t.Errorf("%s (%q): isError=%v, text %q; want an error naming the file", c.why, c.name, isErr, text)
		}
		if strings.Contains(text, `"files"`) {
			t.Errorf("%s: a path was returned: %s", c.why, text)
		}
	}
	if b, err := os.ReadFile(outside); err != nil || string(b) != "not ours" {
		t.Errorf("the file outside was touched: %q %v", b, err)
	}
}

func TestDownloadCreatesAMissingDirectoryWithMode0700(t *testing.T) {
	skipOnWindows(t, "Windows has no Unix permission bits: the directory takes the access of its parent")
	root := realTemp(t)
	dir := filepath.Join(root, "a", "b")
	cs := connect(t, fakebackend.NewFromSet(t, recordedSet(t)), dir)

	// Nothing to download: the directory is not made.
	wantError(t, cs, "download_attachments", map[string]any{"id": "id-4"}, "no attachment")
	wantError(t, cs, "download_attachments", map[string]any{"id": "id-2", "names": []string{"nope"}})
	if _, err := os.Stat(filepath.Join(root, "a")); err == nil {
		t.Fatal("the directory was created before there was anything to download")
	}
	ok(t, cs, "download_attachments", map[string]any{"id": "id-2"})
	for _, d := range []string{filepath.Join(root, "a"), dir} {
		fi, err := os.Stat(d)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o700 {
			t.Errorf("%s has mode %o, want 700", d, fi.Mode().Perm())
		}
	}
	// An existing directory keeps its mode.
	if err := os.Chmod(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	ok(t, cs, "download_attachments", map[string]any{"id": "id-2"})
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o750 {
		t.Errorf("an existing directory was changed to %o", fi.Mode().Perm())
	}
}

func TestAFailureAfterAFileWasWrittenNamesWhatWasWritten(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	get, _ := b.Get("m1")
	d1, _ := b.Download("m1", "a1", "/x")
	d3, _ := b.Download("m1", "a3", "/x")
	f := fakebackend.New(t,
		fakebackend.Run{Argv: get, Stdout: twoAttachments},
		fakebackend.Run{Argv: d1, Stdout: `{"name":"one.txt"}`},
		fakebackend.Run{Argv: d3, Stderr: "Error: disk\n", Exit: 7},
	)
	dir := realTemp(t)
	wantError(t, connect(t, f, dir), "download_attachments", map[string]any{"id": "m1"}, "disk", filepath.Join(dir, "one.txt"))
}

func TestResolveDir(t *testing.T) {
	skipOnWindows(t, "creating a symbolic link needs a privilege an ordinary Windows user does not have")
	root := realTemp(t)
	if err := os.Mkdir(filepath.Join(root, "real"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "real"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ in, want string }{
		{filepath.Join(root, "real"), filepath.Join(root, "real")},
		{filepath.Join(root, "link"), filepath.Join(root, "real")},
		{filepath.Join(root, "link", "sub", "deeper"), filepath.Join(root, "real", "sub", "deeper")},
		{filepath.Join(root, "link") + "/", filepath.Join(root, "real")},
		{filepath.Join(root, "real", "..", "other"), filepath.Join(root, "other")},
	} {
		if got, err := server.ResolveDir(c.in); err != nil || got != c.want {
			t.Errorf("ResolveDir(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
	for _, in := range []string{"", "relative/dir", "~/Downloads", "./x"} {
		if got, err := server.ResolveDir(in); err == nil {
			t.Errorf("ResolveDir(%q) = %q, want an error", in, got)
		}
	}
	// A file where a directory is needed is not made into one.
	if err := os.WriteFile(filepath.Join(root, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := server.ResolveDir(filepath.Join(root, "file", "sub")); err == nil {
		t.Errorf("a path below a file resolved to %q", got)
	}
}

// The backend gives a new file the default permissions of its folder (since v5.10.0,
// 0644 under the usual umask); a downloaded attachment is readable by its owner
// only, even when the download directory exists with wider access, and is never
// open to others on the way: the backend writes it into a private staging
// directory, which is gone afterwards.
func TestADownloadedAttachmentIsReadableByItsOwnerOnly(t *testing.T) {
	skipOnWindows(t, "Windows has no Unix permission bits; its behaviour is unchanged")
	b := protoncmd.Builder{Profile: "test"}
	get, _ := b.Get("m1")
	d1, _ := b.Download("m1", "a1", "/x")
	f := fakebackend.New(t,
		fakebackend.Run{Argv: get, Stdout: `{"attachments":[{"id":"a1","name":"one.txt","disposition":"attachment"}]}`},
		fakebackend.Run{Argv: d1, Stdout: `{"name":"one.txt"}`},
	)
	dir := realTemp(t)
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	got := files(t, ok(t, connect(t, f, dir), "download_attachments", map[string]any{"id": "m1"}))
	if fi, err := os.Stat(got[0]); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the attachment has mode %v (%v), want 600", fi.Mode().Perm(), err)
	}
	for _, c := range f.Calls(t) {
		for _, a := range c.Argv {
			if v, ok := strings.CutPrefix(a, "--dest-dir="); ok {
				if fi, err := os.Stat(v); err == nil || !os.IsNotExist(err) {
					t.Errorf("the staging directory %s is still there (%v, %v)", v, fi, err)
				}
				if filepath.Dir(v) != dir {
					t.Errorf("the backend wrote to %s, not into a directory of %s", v, dir)
				}
			}
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".staging-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}
