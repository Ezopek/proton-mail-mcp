// Command fixturerecord records sanitised responses of the pinned proton
// executable for the tests. It runs only commands of the server's command map,
// always with --dry-run when it reads a message, scrubs every response, runs the
// leak lint and writes one directory that is ready to commit. The default run
// reads (stage 1); --stage2 sends mail to the profile's own address and changes
// the messages that run created, and nothing else; --stage3 makes drafts, among
// them replies in a thread, and sends mail to the profile's own address and one
// of the drafts; --stage4 records the path the send and reply tools take, through
// drafts, to one message the person names; --stage5 records the filter commands: it
// makes two filters of its own and sends one message to the profile's own address;
// --stage6 records the change of a saved draft and the option that leaves the
// signature out: it makes drafts of its own and sends nothing; --sieve-filters
// records the two builders of a filter made from a Sieve script: it makes two filters
// of its own on the profile and sends one message to it from a second test account,
// the --sender.
// docs/recording.md says who runs it, with what, what it changes on the account and
// how to hand the result over.
//
//	fixturerecord [--backend PATH] [--out DIR] [--state-dir DIR] PROFILE
//	fixturerecord --stage2 [--label NAME] [--backend PATH] [--out DIR] PROFILE
//	fixturerecord --stage3 [--backend PATH] [--out DIR] PROFILE
//	fixturerecord --stage4 --parent ID [--plus-parent ID] [--backend PATH] [--out DIR] PROFILE
//	fixturerecord --stage5 [--folder NAME] [--label NAME] [--backend PATH] [--out DIR] PROFILE
//	fixturerecord --stage6 --parent ID [--backend PATH] [--out DIR] PROFILE
//	fixturerecord --sieve-filters --sender PROFILE [--backend PATH] [--out DIR] PROFILE
//	fixturerecord --offline [--backend PATH] --out DIR
//	fixturerecord --list-commands
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/Ezopek/proton-mail-mcp/internal/backendlock"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
)

const usage = `usage: fixturerecord [--backend PATH] [--out DIR] PROFILE
       fixturerecord --stage2 [--label NAME] [--backend PATH] [--out DIR] PROFILE
       fixturerecord --stage3 [--backend PATH] [--out DIR] PROFILE
       fixturerecord --stage4 --parent ID [--plus-parent ID] [--backend PATH] [--out DIR] PROFILE
       fixturerecord --stage5 [--folder NAME] [--label NAME] [--backend PATH] [--out DIR] PROFILE
       fixturerecord --stage6 --parent ID [--backend PATH] [--out DIR] PROFILE
       fixturerecord --sieve-filters --sender PROFILE [--backend PATH] [--out DIR] PROFILE
       fixturerecord --offline [--backend PATH] --out DIR
       fixturerecord --list-commands
`

func main() {
	lock, err := backendlock.Embedded()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fixturerecord: %v\n", err)
		os.Exit(1)
	}
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, lock))
}

// run executes one invocation and returns the exit code: 0 on success, 1 when
// the recording failed, 2 for a usage error.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, lock *backendlock.Lock) int {
	fs := flag.NewFlagSet("fixturerecord", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	backend := fs.String("backend", "backend/proton", "the pinned proton executable (installed by tools/backendfetch)")
	stateDir := fs.String("state-dir", "", "the state directory `proton-mail-mcp login` signed the profile in under (absolute; default as for the server)")
	out := fs.String("out", "recorded", "the directory to write the fixture set into")
	offline := fs.Bool("offline", false, "record what the backend says with no session, in an empty home and with no API")
	list := fs.Bool("list-commands", false, "print the command words of the command map and exit")
	stage2 := fs.Bool("stage2", false, "record the commands that change the mailbox and send mail: it SENDS MAIL to the profile's own address")
	stage3 := fs.Bool("stage3", false, "record the commands for drafts: it makes drafts and SENDS MAIL to the profile's own address, and sends one reply draft")
	stage4 := fs.Bool("stage4", false, "record the send and reply path through drafts (needs --parent): it makes drafts and SENDS MAIL to the profile's own addresses only")
	parent := fs.String("parent", "", "with --stage4 or --stage6, the full id of the received message to reply to (one whose Reply-To is not its sender)")
	plusParent := fs.String("plus-parent", "", "with --stage4, the full id of a second received message that arrived on a +tag form of one of the account's addresses: the run also replies to it from its address id and checks that the draft is from the address")
	stage5 := fs.Bool("stage5", false, "record the filter commands: it makes two filters of its own, changes and applies them, and SENDS MAIL to the profile's own address only")
	stage6 := fs.Bool("stage6", false, "record the change of a saved draft and the option that leaves the signature out (needs --parent): it makes drafts, among them a reply draft, and sends nothing")
	sieve := fs.Bool("sieve-filters", false, "record the filters made from a Sieve script (needs --sender): it makes two filters of its own on the profile, changes one, and SENDS MAIL from the --sender profile to the profile, which a filter answers")
	sender := fs.String("sender", "", "with --sieve-filters, the second test account (its profile) that sends the message the filters act on and that gets the vacation reply; a different account from the profile")
	folder := fs.String("folder", "", "with --stage5, the name of a folder of the account's own that the filter files into (default: the first folder of the account)")
	label := fs.String("label", "", "with --stage2 or --stage5, the existing label to attach (default: the first label of the account)")
	// The profile may stand before or after the flags.
	profile, rest := "", args
	if err := fs.Parse(args); err != nil {
		return usageError(stderr, err.Error())
	}
	if fs.NArg() > 0 {
		profile, rest = fs.Arg(0), fs.Args()[1:]
		if err := fs.Parse(rest); err != nil {
			return usageError(stderr, err.Error())
		}
	}
	switch {
	case fs.NArg() != 0:
		return usageError(stderr, fmt.Sprintf("unexpected argument %q", fs.Arg(0)))
	case *list:
		printCommands(stdout)
		return 0
	case *offline && profile != "":
		return usageError(stderr, "--offline takes no profile")
	case !*offline && profile == "":
		return usageError(stderr, "a profile is required")
	}
	if *sieve && (*stage2 || *stage3 || *stage4 || *stage5 || *stage6 || *offline || *label != "" || *folder != "" || *parent != "" || *plusParent != "") {
		return usageError(stderr, "--sieve-filters cannot be combined with --stage2 to --stage6, --offline, --label, --folder, --parent or --plus-parent")
	}
	if *sieve != (*sender != "") {
		return usageError(stderr, "--sieve-filters and --sender go together")
	}
	if *sieve && *sender == profile {
		return usageError(stderr, "--sender must be another profile than the one recorded on")
	}
	if *label != "" && !*stage2 && !*stage5 {
		return usageError(stderr, "--label is only for --stage2 and --stage5")
	}
	if *folder != "" && !*stage5 {
		return usageError(stderr, "--folder is only for --stage5")
	}
	if *stage2 && *offline {
		return usageError(stderr, "--stage2 and --offline cannot be combined")
	}
	if *stage3 && (*stage2 || *offline || *label != "") {
		return usageError(stderr, "--stage3 cannot be combined with --stage2, --offline or --label")
	}
	if *stage4 && (*stage2 || *stage3 || *offline || *label != "") {
		return usageError(stderr, "--stage4 cannot be combined with --stage2, --stage3, --offline or --label")
	}
	if *stage5 && (*stage2 || *stage3 || *stage4 || *offline) {
		return usageError(stderr, "--stage5 cannot be combined with --stage2, --stage3, --stage4 or --offline")
	}
	if *stage6 && (*stage2 || *stage3 || *stage4 || *stage5 || *offline || *label != "" || *folder != "" || *plusParent != "") {
		return usageError(stderr, "--stage6 cannot be combined with --stage2, --stage3, --stage4, --stage5, --offline, --label, --folder or --plus-parent")
	}
	if *plusParent != "" && !*stage4 {
		return usageError(stderr, "--plus-parent is only for --stage4")
	}
	if (*stage4 || *stage6) != (*parent != "") {
		return usageError(stderr, "--stage4 or --stage6 and --parent go together")
	}
	cfg := Config{Backend: *backend, Lock: lock, Profile: profile, Offline: *offline, Stage2: *stage2, Stage3: *stage3, Stage4: *stage4, Stage5: *stage5, Stage6: *stage6, Sieve: *sieve, Sender: *sender, Parent: *parent, PlusParent: *plusParent, Folder: *folder, Label: *label, Out: *out, StateDir: *stateDir, Progress: stdout}
	if err := Run(ctx, cfg); err != nil {
		_, _ = fmt.Fprintf(stderr, "fixturerecord: %v\n", err)
		return 1
	}
	return 0
}

func printCommands(w io.Writer) {
	seen := map[string]bool{}
	var lines []string
	for _, p := range protoncmd.Paths() {
		if line := strings.Join(p, " "); !seen[line] {
			seen[line] = true
			lines = append(lines, line)
		}
	}
	sort.Strings(lines)
	for _, l := range lines {
		_, _ = fmt.Fprintln(w, l)
	}
}

func usageError(stderr io.Writer, msg string) int {
	_, _ = fmt.Fprintf(stderr, "fixturerecord: %s\n%s", msg, usage)
	return 2
}
