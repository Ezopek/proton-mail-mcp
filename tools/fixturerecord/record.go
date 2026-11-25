package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Ezopek/proton-mail-mcp/internal/backendlock"
	"github.com/Ezopek/proton-mail-mcp/internal/fixtures"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/protonerr"
)

const (
	// listLimit is how many messages each list asks for, and readCount how many
	// of the listed messages are read in full.
	listLimit = 5
	readCount = 3
	// runTimeout bounds one run of the backend.
	runTimeout = 2 * time.Minute
	// searchKeyword is the one fixed word of the recorded search; it is public,
	// so it stays in the argument list as it is.
	searchKeyword = "invoice"
)

// Config is one recording.
type Config struct {
	// Backend is the proton executable to run.
	Backend string
	// Lock, when set, must name the executable: its SHA-256 is checked before
	// anything runs, so the recording is of the pinned version.
	Lock *backendlock.Lock
	// Profile is the signed-in profile to read. An offline recording has none and
	// asks for the backend's default one.
	Profile string
	// Offline records what the backend answers with no session: it runs with an
	// empty home directory and the API pointed at a port nothing listens on, and
	// it accepts a failing exit status.
	Offline bool
	// Out is the directory the fixture set is written into, as Out/fixtures.
	Out string
	// TempDir is where attachments are downloaded to and from where the empty
	// home of an offline recording comes; empty means os.TempDir().
	TempDir string
	// Progress receives what was done, never what was read.
	Progress io.Writer
}

// recorder is the state of one recording.
type recorder struct {
	cfg  Config
	b    protoncmd.Builder
	rec  *fixtures.Recorder
	home string // the empty home of an offline recording
	runs int
}

// Run records the stage-1 commands of the backend into cfg.Out/fixtures. Every
// argument list it runs is made by internal/protoncmd, so "messages get" always
// has --dry-run and nothing outside the stage-1 command map is ever run. Every
// response is scrubbed in memory before it is kept, the set is written only
// when all of it is scrubbed, and the leak lint runs over what was written.
func Run(ctx context.Context, cfg Config) error {
	if cfg.Backend == "" || cfg.Out == "" {
		return errors.New("a backend and an output directory are required")
	}
	if cfg.Profile == "" && !cfg.Offline {
		return errors.New("a profile is required")
	}
	if cfg.Progress == nil {
		cfg.Progress = io.Discard
	}
	if cfg.Lock != nil {
		if err := cfg.Lock.VerifyFile("", cfg.Backend); err != nil {
			return err
		}
	}
	if cfg.TempDir == "" {
		cfg.TempDir = os.TempDir()
	}
	r := &recorder{cfg: cfg, b: protoncmd.Builder{Profile: cfg.Profile}, rec: fixtures.NewRecorder()}
	if cfg.Offline {
		home, err := os.MkdirTemp(cfg.TempDir, "proton-offline-home-")
		if err != nil {
			return err
		}
		defer func() { _ = os.RemoveAll(home) }() // ours, and the recording is already decided
		r.home = home
	}
	var err error
	if cfg.Offline {
		err = r.offline(ctx)
	} else {
		err = r.online(ctx)
	}
	if err != nil {
		return err
	}
	dir := filepath.Join(cfg.Out, fixtures.FixturesDir)
	if err := r.rec.Write(dir); err != nil {
		return err
	}
	findings, err := fixtures.LintSet(dir)
	if err != nil {
		return err
	}
	if len(findings) > 0 {
		_ = os.RemoveAll(dir) // never leave a set that fails its own lint behind
		return fmt.Errorf("the leak lint found %d unscrubbed values, first: %s; nothing was kept", len(findings), findings[0])
	}
	_, _ = fmt.Fprintf(cfg.Progress, "recorded %d runs into %s; the leak lint is clean\n", r.runs, dir)
	return nil
}

// offline runs one argument list of each shape with no session.
func (r *recorder) offline(ctx context.Context) error {
	get, _ := r.b.Get("OfflineMessage")
	text, _ := r.b.BodyText("OfflineMessage")
	list, _ := r.b.List(protoncmd.ListFilter{Folder: "inbox", Limit: listLimit})
	search, _ := r.b.List(protoncmd.ListFilter{Folder: "all", Keyword: searchKeyword, Unread: true, Limit: listLimit})
	dl, _ := r.b.Download("OfflineMessage", "OfflineAttachment", filepath.Join(r.cfg.TempDir, "offline-attachments"))
	for _, argv := range [][]string{r.b.Folders(), r.b.Labels(), r.b.Addresses(), list, search, get, text, dl} {
		if _, err := r.run(ctx, argv, false); err != nil {
			return err
		}
	}
	return nil
}

// online reads the mailbox: the three settings lists, a list and a search, the
// first messages in full, and one attachment into a directory that is removed.
func (r *recorder) online(ctx context.Context) error {
	for _, argv := range [][]string{r.b.Folders(), r.b.Labels(), r.b.Addresses()} {
		if _, err := r.run(ctx, argv, true); err != nil {
			return err
		}
	}
	list, err := r.b.List(protoncmd.ListFilter{Limit: listLimit})
	if err != nil {
		return err
	}
	listed, err := r.run(ctx, list, true)
	if err != nil {
		return err
	}
	search, err := r.b.List(protoncmd.ListFilter{Folder: "all", Keyword: searchKeyword, Unread: true, Limit: listLimit})
	if err != nil {
		return err
	}
	if _, err := r.run(ctx, search, true); err != nil {
		return err
	}
	var page struct {
		Messages []struct {
			ID             string `json:"id"`
			NumAttachments int    `json:"num_attachments"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(listed, &page); err != nil || page.Messages == nil {
		return errors.New("the list has no messages array; nothing was kept")
	}
	var download []string // the message and the attachment of the first attachment found
	for i, m := range page.Messages {
		if i >= readCount && (download != nil || m.NumAttachments == 0) {
			continue
		}
		get, err := r.b.Get(m.ID)
		if err != nil {
			return err
		}
		full, err := r.run(ctx, get, true)
		if err != nil {
			return err
		}
		var msg struct {
			MIMEType    string `json:"mime_type"`
			Attachments []struct {
				ID          string `json:"id"`
				Disposition string `json:"disposition"`
			} `json:"attachments"`
		}
		if err := json.Unmarshal(full, &msg); err != nil {
			return fmt.Errorf("a message has an unexpected shape: %w", err)
		}
		if msg.MIMEType == "text/html" {
			text, err := r.b.BodyText(m.ID)
			if err != nil {
				return err
			}
			if _, err := r.run(ctx, text, true); err != nil {
				return err
			}
		}
		for _, a := range msg.Attachments {
			if download == nil && a.Disposition != "inline" {
				download = []string{m.ID, a.ID}
			}
		}
	}
	if download == nil {
		_, _ = fmt.Fprintln(r.cfg.Progress, "no listed message has a non-inline attachment: none was downloaded")
		return nil
	}
	dir, err := os.MkdirTemp(r.cfg.TempDir, "proton-recording-attachment-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }() // the downloaded file is real mail; it is never kept
	dl, err := r.b.Download(download[0], download[1], dir)
	if err != nil {
		return err
	}
	_, err = r.run(ctx, dl, true)
	return err
}

// run starts the backend with argv, records the answer and returns the first
// JSON value of its stdout (nil for a text run). When mustSucceed is set, any
// failure is an error and nothing of the run is kept; when it is not (the offline
// recording), a success is the error, because with no session nothing can succeed.
func (r *recorder) run(ctx context.Context, argv []string, mustSucceed bool) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.cfg.Backend, argv...)
	cmd.Env = r.env()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	exit := 0
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return nil, fmt.Errorf("starting the backend: %w", err)
		}
		exit = ee.ExitCode()
	}
	var first json.RawMessage
	if mustSucceed {
		var err error
		if fixtures.IsBodyOnly(argv) {
			_, err = protonerr.Text(exit, stdout.Bytes(), stderr.Bytes())
		} else {
			first, err = protonerr.Parse(exit, stdout.Bytes(), stderr.Bytes())
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w; nothing was kept", strings.Join(commandWords(argv), " "), err)
		}
	} else if exit == 0 {
		return nil, fmt.Errorf("%s succeeded with no session: the isolation did not hold; nothing was kept", strings.Join(commandWords(argv), " "))
	}
	if err := r.rec.Record(argv, stdout.Bytes(), stderr.Bytes(), exit); err != nil {
		return nil, err
	}
	r.runs++
	_, _ = fmt.Fprintf(r.cfg.Progress, "ran %s (exit %d)\n", strings.Join(commandWords(argv), " "), exit)
	return first, nil
}

// commandWords is the command part of argv, for the progress line: the leading
// words up to the first flag.
func commandWords(argv []string) []string {
	for i, a := range argv {
		if strings.HasPrefix(a, "-") {
			return argv[:i]
		}
	}
	return argv
}

// env is the environment of the backend. A recording of a signed-in profile
// runs in the person's own environment, so the profile is found; an offline
// recording runs in an empty one, with the API at a port nothing listens on.
func (r *recorder) env() []string {
	if !r.cfg.Offline {
		return os.Environ()
	}
	return []string{
		"PATH=/usr/bin:/bin",
		"HOME=" + r.home,
		"XDG_CONFIG_HOME=" + filepath.Join(r.home, "config"),
		"XDG_DATA_HOME=" + filepath.Join(r.home, "data"),
		"XDG_STATE_HOME=" + filepath.Join(r.home, "state"),
		"XDG_CACHE_HOME=" + filepath.Join(r.home, "cache"),
		"TERM=dumb", "NO_COLOR=1",
		"PROTON_API_URL=http://127.0.0.1:1",
	}
}
