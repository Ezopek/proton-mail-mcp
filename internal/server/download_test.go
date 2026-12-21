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

	// The recorded backend names the file it wrote; stand in for the write.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "name-8"), []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := files(t, ok(t, cs, "download_attachments", map[string]any{"id": "id-2"}))
	if !slices.Equal(got, []string{filepath.Join(dir, "name-8")}) {
		t.Errorf("files = %v", got)
	}
	// By name: the same attachment.
	got = files(t, ok(t, cs, "download_attachments", map[string]any{"id": "id-2", "names": []string{"name-8"}}))
	if !slices.Equal(got, []string{filepath.Join(dir, "name-8")}) {
		t.Errorf("files by name = %v", got)
	}

	var downloads int
	for _, c := range f.Calls(t) {
		if c.Argv[2] != "attachments" {
			continue
		}
		downloads++
		if !slices.Contains(c.Argv, "--dest-dir="+dir) {
			t.Errorf("no --dest-dir=%s in %v", dir, c.Argv)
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
		{"link", "a symlink to a file outside"},
		{"dirlink/x", "through a symlinked directory"},
		{".", "the directory itself"},
		{"..", "the parent"},
		{"missing.txt", "not there"},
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
	// The fake writes nothing, so the download ends in an error, but the directory is made first.
	wantError(t, cs, "download_attachments", map[string]any{"id": "id-2"}, `"name-8"`)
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
	wantError(t, cs, "download_attachments", map[string]any{"id": "id-2"}, `"name-8"`)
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
	if err := os.WriteFile(filepath.Join(dir, "one.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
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
// 0644 under the usual umask); a downloaded attachment stays readable by its owner
// only, even when the download directory already exists with wider access.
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
	path := filepath.Join(dir, "one.txt")
	if err := os.WriteFile(path, []byte("synthetic"), 0o644); err != nil { // what the backend leaves
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil { // whatever the umask was
		t.Fatal(err)
	}
	files(t, ok(t, connect(t, f, dir), "download_attachments", map[string]any{"id": "m1"}))
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the attachment has mode %v (%v), want 600", fi.Mode().Perm(), err)
	}
}
