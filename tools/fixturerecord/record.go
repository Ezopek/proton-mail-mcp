package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Ezopek/proton-mail-mcp/internal/backendenv"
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
	// Stage2 records the commands that change the mailbox and send mail, on the
	// profile, instead of the read-only ones. It sends mail: see stageTwo.
	Stage2 bool
	// Stage3 records the commands for drafts, on the profile: it makes drafts,
	// sends mail to the profile's own address and sends one reply draft. See
	// stageThree.
	Stage3 bool
	// Stage4 records the whole path the send and reply tools take (a send and a
	// reply through a draft, and a reply from an address id to a message whose Reply-To
	// is not its sender), on the profile, to one received message that is named by
	// Parent. See stageFour.
	Stage4 bool
	// Parent is the full id of the received message that a stage-4 or a stage-6 run
	// replies to.
	Parent string
	// PlusParent, optional, is the full id of a second received message that arrived
	// on a "+tag" form of one of the profile's addresses; a stage-4 run then also
	// replies to it from its address id and checks the sender. See stageFour.
	PlusParent string
	// Stage5 records the filter commands, on the profile: it makes two filters of
	// its own, changes, orders and applies them, and sends one message to the
	// profile's own address. See stageFive.
	Stage5 bool
	// Stage6 records the commands that change a saved draft, and the option that
	// leaves the signature out, on the profile: it makes drafts of its own, changes
	// them and reads them back, and sends nothing. It replies, as a draft, to the one
	// received message that Parent names. See stageSix.
	Stage6 bool
	// Sieve records the two builders of a filter made from a Sieve script, on the
	// profile: it makes two filters from scripts, changes one, and sends one message
	// from the profile named by Sender to the profile, which the filters answer and
	// mark to expire. See stageSieve.
	Sieve bool
	// Sender is the signed-in profile of the second test account that a Sieve run
	// sends its message from; the vacation reply goes back to it. Only a Sieve run
	// takes one, and it is not Profile.
	Sender string
	// Folder is the name (or the id) of a folder of the profile's own that a stage-5
	// run files into. Empty means the first folder the account has.
	Folder string
	// Label is the name of an existing label of the profile that a stage-2 run
	// attaches to the messages it made and detaches again, and that a stage-5 run
	// adds with its filter. Empty means the first label the account has.
	Label string
	// Sleep waits between two looks for the effect of a filter in a stage-5 run;
	// nil means time.Sleep. Tests give a function that does not wait.
	Sleep func(time.Duration)
	// Rand is where the random part of a stage-2 subject comes from; nil means
	// crypto/rand. Tests give it a fixed one.
	Rand io.Reader
	// Offline records what the backend answers with no session: it runs with an
	// empty home directory and the API pointed at a port nothing listens on, and
	// it accepts a failing exit status.
	Offline bool
	// StateDir is the state directory of a recording on a signed-in profile, as
	// for the server (see internal/backendenv): the backend runs in its private
	// home inside it, where `proton-mail-mcp login` signed it in. Empty means
	// the default one. An offline recording ignores it.
	StateDir string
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
	cfg    Config
	b      protoncmd.Builder
	sender protoncmd.Builder // the other test account of a sieve run; never used by another run
	rec    *fixtures.Recorder
	home   string   // the empty home of an offline recording
	env    []string // the environment of a recording on a signed-in profile
	runs   int
}

// Run records the commands of the backend into cfg.Out/fixtures: the read-only
// ones, or with cfg.Stage2 the ones that change the mailbox and send mail. Every
// argument list it runs is made by internal/protoncmd, so "messages get" always
// has --dry-run and nothing outside the command map is ever run. Every
// response is scrubbed in memory before it is kept, the set is written only
// when all of it is scrubbed, and the leak lint runs over what was written.
func Run(ctx context.Context, cfg Config) error {
	if cfg.Backend == "" || cfg.Out == "" {
		return errors.New("a backend and an output directory are required")
	}
	if cfg.Profile == "" && !cfg.Offline {
		return errors.New("a profile is required")
	}
	if cfg.Stage2 && cfg.Offline {
		return errors.New("a stage-2 recording needs a signed-in profile; it cannot be offline")
	}
	if cfg.Label != "" && !cfg.Stage2 && !cfg.Stage5 {
		return errors.New("a label is only used by a stage-2 or a stage-5 recording")
	}
	if cfg.Folder != "" && !cfg.Stage5 {
		return errors.New("a folder is only used by a stage-5 recording")
	}
	if cfg.Stage3 && (cfg.Offline || cfg.Stage2 || cfg.Label != "") {
		return errors.New("a stage-3 recording needs a signed-in profile and cannot be combined with --offline, --stage2 or --label")
	}
	if cfg.Stage4 && (cfg.Offline || cfg.Stage2 || cfg.Stage3 || cfg.Label != "") {
		return errors.New("a stage-4 recording needs a signed-in profile and cannot be combined with --offline, --stage2, --stage3 or --label")
	}
	if cfg.Stage5 && (cfg.Offline || cfg.Stage2 || cfg.Stage3 || cfg.Stage4) {
		return errors.New("a stage-5 recording needs a signed-in profile and cannot be combined with --offline, --stage2, --stage3 or --stage4")
	}
	if cfg.Stage6 && (cfg.Offline || cfg.Stage2 || cfg.Stage3 || cfg.Stage4 || cfg.Stage5 || cfg.Label != "" || cfg.Folder != "" || cfg.PlusParent != "") {
		return errors.New("a stage-6 recording needs a signed-in profile and cannot be combined with --offline, --stage2, --stage3, --stage4, --stage5, --label, --folder or --plus-parent")
	}
	if (cfg.Stage4 || cfg.Stage6) != (cfg.Parent != "") {
		return errors.New("a stage-4 or a stage-6 recording needs the id of the message to reply to (--parent), and only those take one")
	}
	if cfg.PlusParent != "" && !cfg.Stage4 {
		return errors.New("a plus-alias message to reply to (--plus-parent) is only used by a stage-4 recording")
	}
	if cfg.Sieve && (cfg.Offline || cfg.Stage2 || cfg.Stage3 || cfg.Stage4 || cfg.Stage5 || cfg.Stage6 || cfg.Label != "" || cfg.Folder != "" || cfg.Parent != "" || cfg.PlusParent != "") {
		return errors.New("a sieve recording needs a signed-in profile and cannot be combined with --offline, --stage2 to --stage6, --label, --folder, --parent or --plus-parent")
	}
	if cfg.Sieve != (cfg.Sender != "") || cfg.Sender == cfg.Profile && cfg.Sieve {
		return errors.New("a sieve recording needs a sender profile (--sender) that is not the profile it records on, and only a sieve recording takes one")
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
	r := &recorder{cfg: cfg, b: protoncmd.Builder{Profile: cfg.Profile}, sender: protoncmd.Builder{Profile: cfg.Sender}, rec: fixtures.NewRecorder()}
	if cfg.Offline {
		home, err := os.MkdirTemp(cfg.TempDir, "proton-offline-home-")
		if err != nil {
			return err
		}
		defer func() { _ = os.RemoveAll(home) }() // ours, and the recording is already decided
		r.home = home
	}
	if !cfg.Offline {
		state, err := backendenv.StateDir(runtime.GOOS, os.Getenv, cfg.StateDir)
		if err != nil {
			return err
		}
		r.env = backendenv.Env(runtime.GOOS, os.Environ(), backendenv.Home(runtime.GOOS, state))
	}
	var err error
	switch {
	case cfg.Offline:
		err = r.offline(ctx)
	case cfg.Stage2:
		err = r.stageTwo(ctx)
	case cfg.Stage3:
		err = r.stageThree(ctx)
	case cfg.Stage4:
		err = r.stageFour(ctx)
	case cfg.Stage5:
		err = r.stageFive(ctx)
	case cfg.Stage6:
		err = r.stageSix(ctx)
	case cfg.Sieve:
		err = r.stageSieve(ctx)
	default:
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
	// The attachment is read before the session is looked for, so it has to exist.
	// It is made in a directory of its own, which is removed afterwards.
	attachDir, err := os.MkdirTemp(r.cfg.TempDir, "proton-offline-attachment-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(attachDir) }() // ours
	attach := filepath.Join(attachDir, offlineAttachment)
	if err := os.WriteFile(attach, []byte(attachmentText), 0o600); err != nil {
		return err
	}
	for _, c := range append(append(append(offlineStageTwo(r.b, attach), offlineStageThree(r.b, attach)...), offlineStageFive(r.b)...), offlineStageSix(r.b, attach)...) {
		if _, err := r.runWith(ctx, c.Argv, c.Stdin, false, nil); err != nil {
			return err
		}
	}
	return nil
}

// offlineStageTwo is one argument list of each stage-2 command, with made-up
// values: what the backend says to it with no session shows that its flags parse.
func offlineStageTwo(b protoncmd.Builder, attach string) []protoncmd.Command {
	ids := []string{offlineID("OfflineMessage"), offlineID("OfflineMessageTwo")}
	var out []protoncmd.Command
	for _, argv := range [][]string{
		must(b.Move("archive", ids...)), must(b.Label("OfflineLabel", ids...)), must(b.Unlabel("OfflineLabel", ids...)),
		must(b.MarkRead(ids...)), must(b.MarkUnread(ids...)), must(b.Trash(ids...)),
	} {
		out = append(out, protoncmd.Command{Argv: argv})
	}
	send, _ := b.Send(protoncmd.SendSpec{To: []string{"offline@example.test"}, Subject: "Offline subject", Body: "Offline body.", Attach: []string{attach}})
	reply, _ := b.Reply(offlineID("OfflineMessage"), protoncmd.ReplySpec{Body: "Offline body.", Attach: []string{attach}, Everyone: true})
	return append(out, send, reply)
}

// offlineStageThree is the same for the three commands of stage 3.
func offlineStageThree(b protoncmd.Builder, attach string) []protoncmd.Command {
	create, _ := b.DraftCreate(protoncmd.SendSpec{To: []string{"offline@example.test"}, Subject: "Offline subject", Body: "Offline body.", Attach: []string{attach}})
	reply, _ := b.ReplyDraft(offlineID("OfflineMessage"), protoncmd.ReplySpec{Body: "Offline body.", Attach: []string{attach}, Everyone: true})
	send := must(b.DraftSend(offlineID("OfflineDraft")))
	return []protoncmd.Command{create, reply, {Argv: send}}
}

// offlineStageFive is the same for the eight filter commands of stage 5.
func offlineStageFive(b protoncmd.Builder) []protoncmd.Command {
	id, other := offlineID("OfflineFilter"), offlineID("OfflineFilterTwo")
	rule := protoncmd.FilterSpec{
		Name:       "Offline filter",
		Conditions: []protoncmd.FilterCondition{{Field: protoncmd.FieldSubject, Comparator: protoncmd.Contains, Value: "Offline subject"}},
		Into:       "OfflineFolder", Labels: []string{"OfflineLabel"}, MarkRead: true,
	}
	var out []protoncmd.Command
	for _, argv := range [][]string{
		b.FiltersList(), must(b.FilterGet(id)), must(b.FilterCreate(rule)), must(b.FilterUpdate(id, rule)),
		must(b.FilterEnable(id)), must(b.FilterDisable(id)), must(b.FilterReorder(other, id)), must(b.FilterApply(id)),
	} {
		out = append(out, protoncmd.Command{Argv: argv})
	}
	return out
}

// offlineStageSix is the same for the new shapes of stage 6: the two drafts that leave
// the signature out and the update of a draft.
func offlineStageSix(b protoncmd.Builder, attach string) []protoncmd.Command {
	create, _ := b.DraftCreate(protoncmd.SendSpec{To: []string{"offline@example.test"}, Subject: "Offline subject", Body: "Offline body.", Attach: []string{attach}, NoSignature: true})
	reply, _ := b.ReplyDraft(offlineID("OfflineMessage"), protoncmd.ReplySpec{Body: "Offline body.", NoSignature: true})
	update, _ := b.DraftUpdate(offlineID("OfflineDraft"), protoncmd.UpdateSpec{
		From: "offline@example.test", To: []string{"offline@example.test"}, CC: []string{"offline@example.test"}, BCC: []string{"offline@example.test"},
		Subject: "Offline subject", Body: "Offline body.", Attach: []string{attach}, Detach: []string{offlineAttachment}, NoSignature: true})
	return []protoncmd.Command{create, reply, update}
}

// offlineID is a made-up message id of the form the commands that change messages
// require: 88 characters ending in "==".
func offlineID(s string) string { return s + strings.Repeat("A", 86-len(s)) + "==" }

// must returns argv of a builder that cannot fail on the fixed values it is given.
func must(argv []string, err error) []string {
	if err != nil {
		panic(err)
	}
	return argv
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
	return r.runWith(ctx, argv, "", mustSucceed, nil)
}

// runWith is run for a command that is given standard input (a message body). A
// run with a judge (a send, or a command that makes a draft) is judged by it
// first, so that a failure that leaves the message possibly sent says so.
func (r *recorder) runWith(ctx context.Context, argv []string, stdin string, mustSucceed bool, judge judgement) (json.RawMessage, error) {
	stdout, stderr, exit, err := r.start(ctx, argv, stdin)
	if err != nil {
		return nil, err
	}
	var first json.RawMessage
	if mustSucceed {
		var err error
		switch {
		case fixtures.IsBodyOnly(argv):
			_, err = protonerr.Text(exit, stdout, stderr)
		case judge != nil:
			if err = judge(exit, stdout, stderr); err == nil {
				first, err = protonerr.Parse(exit, stdout, stderr)
			}
		default:
			first, err = protonerr.Parse(exit, stdout, stderr)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w; nothing was kept", strings.Join(commandWords(argv), " "), err)
		}
	} else if exit == 0 {
		return nil, fmt.Errorf("%s succeeded with no session: the isolation did not hold; nothing was kept", strings.Join(commandWords(argv), " "))
	}
	if err := r.rec.Record(argv, stdout, stderr, exit); err != nil {
		return nil, err
	}
	r.runs++
	_, _ = fmt.Fprintf(r.cfg.Progress, "ran %s (exit %d)\n", strings.Join(commandWords(argv), " "), exit)
	return first, nil
}

// start runs the backend once with argv and stdin and returns what it printed and
// its exit status. A start that fails to launch, or is killed by the timeout, is an
// error; a nonzero exit status is not.
func (r *recorder) start(ctx context.Context, argv []string, stdin string) (stdout, stderr []byte, exit int, err error) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.cfg.Backend, argv...) // #nosec G204 -- recorder tool run by hand: it runs the backend executable named in its own flags, with no shell
	cmd.Env = r.environment()
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return nil, nil, 0, fmt.Errorf("starting the backend: %w", err)
		}
		exit = ee.ExitCode()
	}
	return out.Bytes(), errOut.Bytes(), exit, nil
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
func (r *recorder) environment() []string {
	if !r.cfg.Offline {
		return r.env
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

// offlineAttachment is the name of the file that stands for an attachment in the
// offline recording.
const offlineAttachment = "offline-attachment.txt"

// The text of what a stage-2 run sends, and the name of the one file it attaches.
const (
	sentBody       = "Synthetic message of a recording run."
	replyBody      = "Synthetic reply of a recording run."
	attachmentName = "fixturerecord-attachment.txt"
	attachmentText = "Synthetic attachment of a recording run.\n"
)

// stageTwo is the recording of the commands that change the mailbox and send
// mail, on a test account. It sends one message to the profile's own address with
// one generated attachment, replies and replies to everyone to it (the reply goes
// to the parent's recipients, here the profile itself), and changes only the
// messages those three runs created, which it names by the ids they printed:
// moves, labels, unlabels, marks read and unread, and trashes them. It reads the
// profile's addresses and labels first, and stops before it sends anything when
// there is no address to send from or no label to attach. docs/recording.md says
// what it leaves behind.
func (r *recorder) stageTwo(ctx context.Context) error {
	subject, err := r.subject()
	if err != nil {
		return err
	}

	addresses, err := r.run(ctx, r.b.Addresses(), true)
	if err != nil {
		return err
	}
	own, err := ownAddress(addresses)
	if err != nil {
		return err
	}
	labels, err := r.run(ctx, r.b.Labels(), true)
	if err != nil {
		return err
	}
	label, err := pickLabel(labels, r.cfg.Label)
	if err != nil {
		return err
	}

	attachment, cleanup, err := r.attachmentFile("proton-recording-stage2-")
	if err != nil {
		return err
	}
	defer cleanup()

	send, err := r.b.Send(protoncmd.SendSpec{To: []string{own}, Subject: subject, Body: sentBody, Attach: []string{attachment}})
	if err != nil {
		return err
	}
	sent, err := r.sendOne(ctx, send)
	if err != nil {
		return err
	}
	var replies [2]string
	for i, everyone := range []bool{false, true} {
		reply, err := r.b.Reply(sent, protoncmd.ReplySpec{Body: replyBody, Attach: []string{attachment}, Everyone: everyone})
		if err != nil {
			return err
		}
		if replies[i], err = r.sendOne(ctx, reply); err != nil {
			return err
		}
	}

	// Only the messages this run created, by the ids it was given for them.
	created := []string{sent, replies[0], replies[1]}
	for _, step := range []struct {
		action string
		ids    []string
		argv   func(ids ...string) ([]string, error)
	}{
		{"moved", created[:1], func(ids ...string) ([]string, error) { return r.b.Move("archive", ids...) }},
		{"labelled", created[:2], func(ids ...string) ([]string, error) { return r.b.Label(label, ids...) }},
		{"unlabelled", created[:2], func(ids ...string) ([]string, error) { return r.b.Unlabel(label, ids...) }},
		{"marked_read", created[:1], r.b.MarkRead},
		{"marked_unread", created[:1], r.b.MarkUnread},
		{"trashed", created, r.b.Trash},
	} {
		argv, err := step.argv(step.ids...)
		if err != nil {
			return err
		}
		out, err := r.run(ctx, argv, true)
		if err != nil {
			return err
		}
		res, err := protonerr.ParseResult(0, out, nil, step.action)
		if err != nil {
			return fmt.Errorf("%s: %w; nothing was kept", strings.Join(commandWords(argv), " "), err)
		}
		if res.Count != len(step.ids) || !sameIDs(res.IDs, step.ids) {
			return fmt.Errorf("%s reached %d of the %d messages; nothing was kept", strings.Join(commandWords(argv), " "), res.Count, len(step.ids))
		}
	}
	return nil
}

// judgement decides whether one finished run of a command was a success.
type judgement func(code int, stdout, stderr []byte) error

// parser is one of the functions of protonerr that read the result of a command
// that makes something.
type parser func(code int, stdout, stderr []byte) (protonerr.Result, error)

// runResult runs a command that is given standard input and prints a result,
// judged by parse, and returns that result. A failure is an error and nothing of
// the run is kept.
func (r *recorder) runResult(ctx context.Context, c protoncmd.Command, parse parser) (protonerr.Result, error) {
	out, err := r.runWith(ctx, c.Argv, c.Stdin, true, func(code int, stdout, stderr []byte) error {
		_, err := parse(code, stdout, stderr)
		return err
	})
	if err != nil {
		return protonerr.Result{}, err
	}
	return parse(0, out, nil)
}

// subject makes the subject of this run's messages, from a random part, and says
// it, so that the person can find the messages in the mail app.
func (r *recorder) subject() (string, error) {
	nonce := make([]byte, 6)
	source := r.cfg.Rand
	if source == nil {
		source = rand.Reader
	}
	if _, err := io.ReadFull(source, nonce); err != nil {
		return "", err
	}
	subject := "fixturerecord " + hex.EncodeToString(nonce)
	_, _ = fmt.Fprintf(r.cfg.Progress, "the messages of this run have the subject %q\n", subject)
	return subject, nil
}

// attachmentFile writes the one small file a run attaches, into a directory of its
// own, and returns its path and the function that removes the directory: it holds
// only the file this run made.
func (r *recorder) attachmentFile(prefix string) (path string, cleanup func(), err error) {
	dir, err := os.MkdirTemp(r.cfg.TempDir, prefix)
	if err != nil {
		return "", nil, err
	}
	path = filepath.Join(dir, attachmentName)
	if err := os.WriteFile(path, []byte(attachmentText), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, err
	}
	return path, func() { _ = os.RemoveAll(dir) }, nil
}

// sendOne runs a send or a reply and returns the id of the message it made.
func (r *recorder) sendOne(ctx context.Context, c protoncmd.Command) (string, error) {
	res, err := r.runResult(ctx, c, protonerr.ParseSend)
	if err != nil {
		return "", err
	}
	return res.IDs[0], nil
}

func sameIDs(got, want []string) bool {
	g, w := slices.Clone(got), slices.Clone(want)
	slices.Sort(g)
	slices.Sort(w)
	return slices.Equal(g, w)
}

// ownAddress is the first address of the account that can send, in the order
// the backend lists them (the primary one first).
func ownAddress(list json.RawMessage) (string, error) {
	var l struct {
		Addresses []struct {
			Email  string `json:"email"`
			Status int    `json:"status"`
			Send   int    `json:"send"`
		} `json:"addresses"`
	}
	if err := json.Unmarshal(list, &l); err != nil || l.Addresses == nil {
		return "", errors.New("the address list has no addresses array; nothing was sent")
	}
	for _, a := range l.Addresses {
		if a.Email != "" && a.Status == 1 && a.Send == 1 {
			return a.Email, nil
		}
	}
	return "", errors.New("the profile has no address that can send; nothing was sent")
}

// pickLabel is the id of the requested label (given by name or id) if the account
// has it, or of the first label it has: the server passes a label to the backend
// by id, so the recording names it by id too. It never makes one: creating a label
// is not in the command map.
func pickLabel(list json.RawMessage, want string) (string, error) {
	var l struct {
		Labels []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"labels"`
	}
	if err := json.Unmarshal(list, &l); err != nil || l.Labels == nil {
		return "", errors.New("the label list has no labels array; nothing was sent")
	}
	for _, x := range l.Labels {
		if x.Name != "" && (want == "" || want == x.Name || want == x.ID) {
			return x.ID, nil
		}
	}
	if want != "" {
		return "", errors.New("the profile has no label of the name given; nothing was sent")
	}
	return "", errors.New("the profile has no label to attach; create one in the mail app first; nothing was sent")
}

// The text of the drafts a stage-3 run makes.
const (
	draftBody = "Synthetic draft of a recording run."
)

// stageThree is the recording of the commands for drafts, on a test account. It
// makes a draft of its own with one generated attachment; sends one message to
// the profile's own address; saves two replies to it as drafts, each with the
// attachment, the second to everyone; reads the sent message and both reply
// drafts, so that a fixture of each shows the conversation it is in, and stops,
// before it sends anything more, unless all three are in one conversation; sends
// the first reply draft with "drafts send"; and reads it again, which must be in
// the same conversation as the message it answers. It acts only on the messages
// it made, by the ids it was given for them. Nothing it makes can be deleted by
// it: docs/recording.md says where each of the messages ends.
func (r *recorder) stageThree(ctx context.Context) error {
	subject, err := r.subject()
	if err != nil {
		return err
	}
	addresses, err := r.run(ctx, r.b.Addresses(), true)
	if err != nil {
		return err
	}
	own, err := ownAddress(addresses)
	if err != nil {
		return err
	}
	attachment, cleanup, err := r.attachmentFile("proton-recording-stage3-")
	if err != nil {
		return err
	}
	defer cleanup()

	create, err := r.b.DraftCreate(protoncmd.SendSpec{To: []string{own}, Subject: subject + " draft", Body: draftBody, Attach: []string{attachment}})
	if err != nil {
		return err
	}
	if _, err := r.runResult(ctx, create, protonerr.ParseDraftCreated); err != nil {
		return err
	}
	send, err := r.b.Send(protoncmd.SendSpec{To: []string{own}, Subject: subject, Body: sentBody, Attach: []string{attachment}})
	if err != nil {
		return err
	}
	sent, err := r.sendOne(ctx, send)
	if err != nil {
		return err
	}
	var drafts [2]string
	for i, everyone := range []bool{false, true} {
		reply, err := r.b.ReplyDraft(sent, protoncmd.ReplySpec{Body: replyBody, Attach: []string{attachment}, Everyone: everyone})
		if err != nil {
			return err
		}
		res, err := r.runResult(ctx, reply, protonerr.ParseDraftSaved)
		if err != nil {
			return err
		}
		drafts[i] = res.IDs[0]
	}

	// The thread: the draft of a reply is in the conversation of the message it
	// answers, before it is sent and after.
	thread, err := r.conversation(ctx, sent)
	if err != nil {
		return err
	}
	for _, d := range drafts {
		if err := r.inThread(ctx, d, thread, "a reply draft"); err != nil {
			return err
		}
	}
	argv, err := r.b.DraftSend(drafts[0])
	if err != nil {
		return err
	}
	out, err := r.runWith(ctx, argv, "", true, func(code int, stdout, stderr []byte) error {
		_, err := protonerr.ParseSendDraft(code, stdout, stderr, drafts[0])
		return err
	})
	if err != nil {
		return err
	}
	if _, err := protonerr.ParseSendDraft(0, out, nil, drafts[0]); err != nil {
		return err
	}
	return r.inThread(ctx, drafts[0], thread, "the reply that was sent as a draft")
}

// conversation reads a message and returns the conversation it is in.
func (r *recorder) conversation(ctx context.Context, id string) (string, error) {
	get, err := r.b.Get(id)
	if err != nil {
		return "", err
	}
	out, err := r.run(ctx, get, true)
	if err != nil {
		return "", err
	}
	var m struct {
		ConversationID string `json:"conversation_id"`
	}
	if err := json.Unmarshal(out, &m); err != nil || m.ConversationID == "" {
		return "", errors.New("a message read in full shows no conversation_id, so a thread cannot be recorded; nothing was kept")
	}
	return m.ConversationID, nil
}

// inThread reads a message and fails unless it is in the conversation want.
func (r *recorder) inThread(ctx context.Context, id, want, what string) error {
	got, err := r.conversation(ctx, id)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("%s is not in the conversation of the message it answers; nothing was kept", what)
	}
	return nil
}
