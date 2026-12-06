package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/backendlock"
	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/fixtures"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
)

// Everything the fake mailbox holds is synthetic: made-up identifiers, an
// invented person and reserved test domains. No mailbox produced any of it.
const (
	m1, m2, m3, m4 = "c3ludGgtbWVzc2FnZS0wMDAxLWFiY2RlZmdoaWo=", "c3ludGgtbWVzc2FnZS0wMDAyLWFiY2RlZmdoaWo=", "c3ludGgtbWVzc2FnZS0wMDAzLWFiY2RlZmdoaWo=", "c3ludGgtbWVzc2FnZS0wMDA0LWFiY2RlZmdoaWo="
	att, inline    = "c3ludGgtYXR0YWNoLTAwMDEtYWJjZGVmZ2hpag==", "c3ludGgtaW5saW5lLTAwMDItYWJjZGVmZ2hpag=="
	person         = "dana.synthetic@mail.synthetic.test"
	secretSubject  = "Synthetic Salary Review"
	secretFolder   = "Synthetic Private Folder"
	secretBody     = "Dear Dana, the synthetic bonus is large."
)

func message(id, subject string) string {
	return `{"id":"` + id + `","conversation_id":"` + id + `","subject":"` + subject + `","from_name":"Dana Synthetic","from_address":"` + person +
		`","time":1893456000,"unread":1,"num_attachments":0,"labels":["0"],"size":100}`
}

func full(id, mime string, attachments string) string {
	return `{"id":"` + id + `","subject":"` + secretSubject + `","from":{"Name":"Dana Synthetic","Address":"` + person + `"},"to":[{"Name":"Dana Synthetic","Address":"` + person +
		`"}],"cc":[],"bcc":[],"body":"` + secretBody + `","mime_type":"` + mime + `","attachments":[` + attachments + `]}`
}

var originals = []string{"1893456000", m1, m2, m3, m4, att, inline, person, "dana.synthetic", secretSubject, secretFolder, secretBody, "Dana", "synthetic-report.pdf"}

// mailbox is what the fake answers for a recording of the signed-in profile.
func mailbox(t *testing.T, b protoncmd.Builder, tmp string) []fakebackend.Run {
	t.Helper()
	list, _ := b.List(protoncmd.ListFilter{Limit: listLimit})
	search, _ := b.List(protoncmd.ListFilter{Folder: "all", Keyword: searchKeyword, Unread: true, Limit: listLimit})
	get := func(id string) []string { a, _ := b.Get(id); return a }
	text := func(id string) []string { a, _ := b.BodyText(id); return a }
	dl, _ := b.Download(m1, att, filepath.Join(tmp, "x"))
	attachments := `{"id":"` + inline + `","name":"logo.png","size":10,"mime_type":"image/png","disposition":"inline"},` +
		`{"id":"` + att + `","name":"synthetic-report.pdf","size":2048,"mime_type":"application/pdf","disposition":"attachment"}`
	return []fakebackend.Run{
		{Argv: b.Folders(), Stdout: `[{"id":"0","name":"Inbox","color":"","type":3},{"id":"` + m4 + `","name":"` + secretFolder + `","path":"` + secretFolder + `","color":"#ff0000","type":3}]`},
		{Argv: b.Labels(), Stdout: `[]`},
		{Argv: b.Addresses(), Stdout: `[{"id":"` + m2 + `","email":"` + person + `","display_name":"Dana Synthetic","type":1,"status":1,"order":1,"send":1,"receive":1,"has_keys":true,"end_to_end":true}]`},
		{Argv: list, Stdout: `{"messages":[` + message(m1, secretSubject) + `,` + message(m2, secretSubject) + `,` + message(m3, secretSubject) + `,` + message(m4, secretSubject) + `],"count":4,"total":4,"page":0,"page_size":25,"has_more":false}`},
		{Argv: search, Stdout: `{"messages":[],"count":0,"total":0,"page":0,"page_size":25,"has_more":false}`},
		{Argv: get(m1), Stdout: full(m1, "text/html", attachments) + "\n" + `{"skipped":"a change that was not made for ` + person + `"}`},
		{Argv: text(m1), Stdout: secretBody + "\n"},
		{Argv: get(m2), Stdout: full(m2, "text/plain", "")},
		{Argv: get(m3), Stdout: full(m3, "text/html", "")},
		{Argv: text(m3), Stdout: secretBody + "\n"},
		{Argv: dl, Stdout: `{"name":"synthetic-report.pdf"}`},
	}
}

// stageOne fails the test unless argv is one the command map can produce and
// carries the flags that make it safe.
func stageOne(t *testing.T, argv []string, destDirKept bool) {
	t.Helper()
	found := false
	for _, p := range protoncmd.Paths() {
		if slices.Equal(argv[:len(p)], p) {
			found = true
		}
	}
	if !found {
		t.Errorf("an argument list outside the command map: %q", argv)
		return
	}
	isGet := argv[2] == "get"
	if isGet != slices.Contains(argv, "--dry-run=true") {
		t.Errorf("--dry-run must be on every get and nowhere else: %q", argv)
	}
	for _, a := range argv {
		switch name, _, _ := strings.Cut(a, "="); name {
		case "--force", "--dest", "--yes", "-y", "--confirm":
			t.Errorf("forbidden flag in %q", argv)
		}
	}
	if destDirKept && argv[2] == "attachments" && !slices.ContainsFunc(argv, func(a string) bool { return strings.HasPrefix(a, "--dest-dir=") }) {
		t.Errorf("a download with no --dest-dir: %q", argv)
	}
}

func readFiles(t *testing.T, dir string) string {
	t.Helper()
	var all strings.Builder
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		all.WriteString(path + "\n" + string(b) + "\n")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all.String()
}

func TestRecordingReadsTheMailboxThroughTheCommandMapAndKeepsNothingReal(t *testing.T) {
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	b := protoncmd.Builder{Profile: "test-profile"}
	f := fakebackend.New(t, mailbox(t, b, tmp)...)
	var progress bytes.Buffer
	if err := Run(context.Background(), Config{Backend: f.Exe, Profile: "test-profile", Out: out, TempDir: tmp, Progress: &progress}); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	if len(calls) != 11 {
		t.Fatalf("%d runs of the backend: %v", len(calls), calls)
	}
	var downloadDir string
	for _, c := range calls {
		stageOne(t, c.Argv, true)
		if !slices.Contains(c.Argv, "--profile=test-profile") {
			t.Errorf("the profile was not passed: %q", c.Argv)
		}
		if slices.Contains(c.Argv, m4) {
			t.Errorf("a fourth message was read: %q", c.Argv)
		}
		for _, a := range c.Argv {
			if v, ok := strings.CutPrefix(a, "--dest-dir="); ok {
				downloadDir = v
			}
		}
	}
	if downloadDir == "" || filepath.Dir(downloadDir) != tmp || !strings.HasPrefix(filepath.Base(downloadDir), "proton-recording-attachment-") {
		t.Errorf("the attachment went to %q, not to a directory made for it in %q", downloadDir, tmp)
	}
	if _, err := os.Stat(downloadDir); !os.IsNotExist(err) {
		t.Errorf("the download directory was not removed: %v", err)
	}
	// Exactly: the three settings lists, a list, a search, the first three messages
	// (a text read for each HTML one) and the one attachment.
	var words []string
	for _, c := range calls {
		words = append(words, strings.Join(commandWords(c.Argv), " ")+"|"+c.Argv[len(commandWords(c.Argv))])
	}
	wantWords := []string{
		"mail settings folders list|--output=json", "mail settings labels list|--output=json", "mail settings addresses list|--output=json",
		"mail messages list|--output=json", "mail messages list|--output=json",
		"mail messages get|--output=json", "mail messages get|--output=text", "mail messages get|--output=json",
		"mail messages get|--output=json", "mail messages get|--output=text", "mail messages attachments download|--output=json",
	}
	if !slices.Equal(words, wantWords) {
		t.Errorf("runs:\n got %q\nwant %q", words, wantWords)
	}

	set := filepath.Join(out, fixtures.FixturesDir)
	files := readFiles(t, out)
	for _, o := range originals {
		if strings.Contains(files, o) {
			t.Errorf("an original value reached the output: %q", o)
		}
	}
	if strings.Contains(files, "test-profile") || strings.Contains(files, tmp) {
		t.Error("the profile name or a private path reached the output")
	}
	if findings, err := fixtures.LintSet(set); err != nil || len(findings) != 0 {
		t.Errorf("the output fails the leak lint: %v %v", findings, err)
	}
	loaded, err := fixtures.Load(set)
	if err != nil || len(loaded.Entries()) != 11 {
		t.Errorf("the output holds %d entries, %v", len(loaded.Entries()), err)
	}
	for _, e := range loaded.Entries() {
		stageOne(t, e, false)
		if e[2] == "attachments" && slices.ContainsFunc(e, func(a string) bool { return strings.HasPrefix(a, "--dest-dir") }) {
			t.Errorf("a private directory is in a recorded argument list: %q", e)
		}
	}
	if !strings.Contains(progress.String(), "leak lint is clean") || strings.Contains(progress.String(), person) || strings.Contains(progress.String(), secretSubject) {
		t.Errorf("progress: %q", progress.String())
	}
}

func TestARecordingThatFailsKeepsNothing(t *testing.T) {
	tmp := t.TempDir()
	b := protoncmd.Builder{Profile: "test-profile"}
	for name, mutate := range map[string]func(runs []fakebackend.Run){
		"not signed in": func(r []fakebackend.Run) {
			r[0].Stdout, r[0].Stderr, r[0].Exit = "", "Error: You are not signed in.\n", 2
		},
		"empty answer":      func(r []fakebackend.Run) { r[3].Stdout = "" },
		"not a list":        func(r []fakebackend.Run) { r[3].Stdout = `{"count":0}` },
		"a refused message": func(r []fakebackend.Run) { r[5].Stdout, r[5].Stderr, r[5].Exit = "", "Error: no such message\n", 3 },
		"a bearer token":    func(r []fakebackend.Run) { r[1].Stderr = "Authorization: Bearer abcdefgh12\n" },
	} {
		runs := mailbox(t, b, tmp)
		mutate(runs)
		out := filepath.Join(t.TempDir(), "out")
		err := Run(context.Background(), Config{Backend: fakebackend.New(t, runs...).Exe, Profile: "test-profile", Out: out, TempDir: tmp})
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Errorf("%s: something was written: %v", name, statErr)
		}
		if strings.Contains(err.Error(), person) || strings.Contains(err.Error(), "abcdefgh12") {
			t.Errorf("%s: the error repeats a value: %v", name, err)
		}
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("the temporary directory was left with %v", entries)
	}
}

func TestAMailboxWithNoAttachmentIsRecordedWithoutADownload(t *testing.T) {
	tmp := t.TempDir()
	b := protoncmd.Builder{Profile: "p"}
	runs := mailbox(t, b, tmp)
	runs[5].Stdout = full(m1, "text/html", "")
	f := fakebackend.New(t, runs[:len(runs)-1]...)
	var progress bytes.Buffer
	if err := Run(context.Background(), Config{Backend: f.Exe, Profile: "p", Out: filepath.Join(t.TempDir(), "o"), TempDir: tmp, Progress: &progress}); err != nil {
		t.Fatal(err)
	}
	if calls := f.Calls(t); len(calls) != 10 || !strings.Contains(progress.String(), "none was downloaded") {
		t.Errorf("%d runs; progress %q", len(calls), progress.String())
	}
}

// attachmentOnlyOnTheFourthMessage is a mailbox where none of the first three
// messages has an attachment and the fourth, which the list says has one, has
// the given attachments.
func attachmentOnlyOnTheFourthMessage(t *testing.T, b protoncmd.Builder, tmp, attachments string) []fakebackend.Run {
	t.Helper()
	runs := mailbox(t, b, tmp)
	i := strings.LastIndex(runs[3].Stdout, `"num_attachments":0`)
	runs[3].Stdout = runs[3].Stdout[:i] + `"num_attachments":1` + runs[3].Stdout[i+len(`"num_attachments":0`):]
	runs[5].Stdout = full(m1, "text/html", "") // the second read of m1 stays
	get4, _ := b.Get(m4)
	dl, _ := b.Download(m4, att, filepath.Join(tmp, "x"))
	return append(runs[:len(runs)-1], fakebackend.Run{Argv: get4, Stdout: full(m4, "text/plain", attachments)},
		fakebackend.Run{Argv: dl, Stdout: `{"action":"downloaded","count":1,"dry_run":false,"name":"synthetic-report.pdf"}`})
}

func TestAnAttachmentOnALaterListedMessageIsDownloaded(t *testing.T) {
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	b := protoncmd.Builder{Profile: "p"}
	attachments := `{"id":"` + inline + `","name":"logo.png","size":10,"mime_type":"image/png","disposition":"inline"},` +
		`{"id":"` + att + `","name":"synthetic-report.pdf","size":2048,"mime_type":"application/pdf","disposition":"attachment"}`
	f := fakebackend.New(t, attachmentOnlyOnTheFourthMessage(t, b, tmp, attachments)...)
	if err := Run(context.Background(), Config{Backend: f.Exe, Profile: "p", Out: out, TempDir: tmp}); err != nil {
		t.Fatal(err)
	}
	var read, downloaded bool
	for _, c := range f.Calls(t) {
		stageOne(t, c.Argv, true)
		read = read || c.Argv[2] == "get" && slices.Contains(c.Argv, m4)
		downloaded = downloaded || c.Argv[2] == "attachments" && slices.Contains(c.Argv, m4) && slices.Contains(c.Argv, att)
	}
	if !read || !downloaded {
		t.Errorf("the fourth message was read: %v, its attachment downloaded: %v", read, downloaded)
	}
	set := filepath.Join(out, fixtures.FixturesDir)
	if findings, err := fixtures.LintSet(set); err != nil || len(findings) != 0 {
		t.Errorf("the output fails the leak lint: %v %v", findings, err)
	}
	loaded, err := fixtures.Load(set)
	if err != nil {
		t.Fatal(err)
	}
	downloads := 0
	for _, e := range loaded.Entries() {
		if e[2] == "attachments" {
			downloads++
			res, _ := loaded.Lookup(e)
			if !strings.Contains(string(res.Stdout), `"action":"downloaded"`) || strings.Contains(string(res.Stdout), "synthetic-report") {
				t.Errorf("the recorded download result: %s", res.Stdout)
			}
		}
	}
	if downloads != 1 {
		t.Errorf("%d downloads recorded", downloads)
	}
}

func TestAMessageWithOnlyInlineAttachmentsIsReadButNotDownloaded(t *testing.T) {
	tmp := t.TempDir()
	b := protoncmd.Builder{Profile: "p"}
	inlineOnly := `{"id":"` + inline + `","name":"logo.png","size":10,"mime_type":"image/png","disposition":"inline"}`
	runs := attachmentOnlyOnTheFourthMessage(t, b, tmp, inlineOnly)
	f := fakebackend.New(t, runs[:len(runs)-1]...)
	var progress bytes.Buffer
	if err := Run(context.Background(), Config{Backend: f.Exe, Profile: "p", Out: filepath.Join(t.TempDir(), "o"), TempDir: tmp, Progress: &progress}); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.Calls(t) {
		if c.Argv[2] == "attachments" {
			t.Errorf("a download of an inline part: %q", c.Argv)
		}
	}
	if !strings.Contains(progress.String(), "none was downloaded") {
		t.Errorf("progress: %q", progress.String())
	}
}

func TestTheBackendMustBeTheLockedOneAndIsNotRunOtherwise(t *testing.T) {
	f := fakebackend.New(t)
	lock, err := backendlock.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	err = Run(context.Background(), Config{Backend: f.Exe, Lock: lock, Profile: "p", Out: filepath.Join(t.TempDir(), "o")})
	if err == nil || !strings.Contains(err.Error(), "the lock says") {
		t.Errorf("an unlocked backend was accepted: %v", err)
	}
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("the unlocked backend was run: %v", calls)
	}
}

func TestRunNeedsABackendAnOutputAndAProfile(t *testing.T) {
	for name, cfg := range map[string]Config{
		"no backend": {Out: "x", Profile: "p"}, "no output": {Backend: "x", Profile: "p"}, "no profile": {Backend: "x", Out: "x"},
	} {
		if err := Run(context.Background(), cfg); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func offlineRuns(b protoncmd.Builder, tmp string) []fakebackend.Run {
	const notSignedIn = "Error: You are not signed in.\nTry:   proton account login\n"
	list, _ := b.List(protoncmd.ListFilter{Folder: "inbox", Limit: listLimit})
	search, _ := b.List(protoncmd.ListFilter{Folder: "all", Keyword: searchKeyword, Unread: true, Limit: listLimit})
	get, _ := b.Get("OfflineMessage")
	text, _ := b.BodyText("OfflineMessage")
	dl, _ := b.Download("OfflineMessage", "OfflineAttachment", filepath.Join(tmp, "offline-attachments"))
	var runs []fakebackend.Run
	for _, argv := range [][]string{b.Folders(), b.Labels(), b.Addresses(), list, search, get, text, dl} {
		runs = append(runs, fakebackend.Run{Argv: argv, Stderr: notSignedIn, Exit: 2})
	}
	attach := filepath.Join(tmp, offlineAttachment)
	for _, c := range append(append(append(offlineStageTwo(b, attach), offlineStageThree(b, attach)...), offlineStageFive(b)...), offlineStageSix(b, attach)...) {
		runs = append(runs, fakebackend.Run{Argv: c.Argv, Stderr: notSignedIn, Exit: 2})
	}
	return runs
}

func TestTheOfflineRecordingRunsInAnEmptyHomeWithNoApi(t *testing.T) {
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	f := fakebackend.New(t, offlineRuns(protoncmd.Builder{}, tmp)...)
	t.Setenv("PROTON_API_URL", "https://api.example.test")
	t.Setenv("PROTON_PROFILE", "someone")
	if err := Run(context.Background(), Config{Backend: f.Exe, Offline: true, Out: out, TempDir: tmp}); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls(t)
	if len(calls) != 30 {
		t.Fatalf("%d runs", len(calls))
	}
	wantEnv := []string{"HOME", "NO_COLOR", "PATH", "PROTON_API_URL", "TERM", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME"}
	if runtime.GOOS == "windows" {
		// Go's os/exec adds SYSTEMROOT to a child's environment on Windows, and nothing else.
		wantEnv = append(wantEnv, "SYSTEMROOT")
		slices.Sort(wantEnv)
	}
	for _, c := range calls {
		stageOne(t, c.Argv, true)
		if c.ProtonAPIURL != "http://127.0.0.1:1" || filepath.Dir(c.Home) != tmp || c.Home == os.Getenv("HOME") {
			t.Errorf("run in home %q with API %q", c.Home, c.ProtonAPIURL)
		}
		if !slices.Equal(c.EnvNames, wantEnv) {
			t.Errorf("the environment was %v, want exactly %v", c.EnvNames, wantEnv)
		}
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("the empty home was not removed: %v", entries)
	}
	set := filepath.Join(out, fixtures.FixturesDir)
	loaded, err := fixtures.Load(set)
	if err != nil || len(loaded.Entries()) != 30 {
		t.Fatalf("%v %v", loaded, err)
	}
	if findings, err := fixtures.LintSet(set); err != nil || len(findings) != 0 {
		t.Errorf("lint: %v %v", findings, err)
	}
	if files := readFiles(t, out); strings.Contains(files, tmp) || !strings.Contains(files, "You are not signed in.") {
		t.Errorf("a path reached the output, or the answer was scrubbed away:\n%s", files)
	}
}

func TestTheOfflineRecordingFailsIfTheBackendFindsASession(t *testing.T) {
	tmp := t.TempDir()
	runs := offlineRuns(protoncmd.Builder{}, tmp)
	runs[0].Exit, runs[0].Stdout, runs[0].Stderr = 0, `[]`, ""
	out := filepath.Join(t.TempDir(), "out")
	err := Run(context.Background(), Config{Backend: fakebackend.New(t, runs...).Exe, Offline: true, Out: out, TempDir: tmp})
	if err == nil || !strings.Contains(err.Error(), "isolation") {
		t.Errorf("a session in an offline recording went unnoticed: %v", err)
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Errorf("something was written: %v", statErr)
	}
}
