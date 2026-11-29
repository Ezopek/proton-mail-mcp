package protoncmd

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// id returns a full message id (88 characters, the form of a Proton id) that
// starts with s.
func id(s string) string { return s + strings.Repeat("A", 86-len(s)) + "==" }

var id1, id2, refID = id("ID1"), id("ID2"), id("MSGREF")

// every builds one argument list per command, with awkward values where a
// value is accepted.
func every(t *testing.T, b Builder) map[Name][]string {
	t.Helper()
	list, err := b.List(ListFilter{Folder: "inbox", From: "a@example.test", Keyword: "invoice", After: "2026-01-01", Before: "2026-02-01", Unread: true, Limit: 10, Page: 2})
	if err != nil {
		t.Fatal(err)
	}
	get, err := b.Get("MSGREF")
	if err != nil {
		t.Fatal(err)
	}
	text, err := b.BodyText("MSGREF")
	if err != nil {
		t.Fatal(err)
	}
	dl, err := b.Download("MSGREF", "ATTREF", "/data/out")
	if err != nil {
		t.Fatal(err)
	}
	out := map[Name][]string{
		MessagesList: list, MessagesGet: get, MessagesBodyText: text,
		FoldersList: b.Folders(), LabelsList: b.Labels(), AddressesList: b.Addresses(), AttachmentDownload: dl,
	}
	for name, argv := range stageTwo(t, b) {
		out[name] = argv
	}
	for name, argv := range stageThree(t, b) {
		out[name] = argv
	}
	for name, argv := range stageFive(t, b) {
		out[name] = argv
	}
	for name, argv := range stageSix(t, b) {
		out[name] = argv
	}
	for name, argv := range stageSieve(t, b) {
		out[name] = argv
	}
	return out
}

// stageSix builds the argument list of the stage-6 command, with every field of an
// update given.
func stageSix(t *testing.T, b Builder) map[Name][]string {
	t.Helper()
	update, err := b.DraftUpdate(id1, UpdateSpec{From: "me@example.test", To: []string{"a@example.test", "b@example.test"}, CC: []string{"c@example.test"},
		BCC: []string{"d@example.test"}, Subject: "Hello", Body: "the body", Attach: []string{"/data/one.txt"}, Detach: []string{"old.txt", id2}, NoSignature: true})
	if err != nil {
		t.Fatal(err)
	}
	return map[Name][]string{DraftsUpdate: update.Argv}
}

// stageThree builds one argument list per stage-3 command.
func stageThree(t *testing.T, b Builder) map[Name][]string {
	t.Helper()
	create, err := b.DraftCreate(SendSpec{From: "me@example.test", To: []string{"a@example.test", "b@example.test"}, CC: []string{"c@example.test"},
		BCC: []string{"d@example.test"}, Subject: "Hello", Body: "the body", Attach: []string{"/data/one.txt", "two.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := b.ReplyDraft(refID, ReplySpec{From: "me@example.test", Body: "the body", Attach: []string{"/data/one.txt"}, Everyone: true})
	if err != nil {
		t.Fatal(err)
	}
	send, err := b.DraftSend(id1)
	if err != nil {
		t.Fatal(err)
	}
	return map[Name][]string{DraftsCreate: create.Argv, MessagesReplyDraft: reply.Argv, DraftsSend: send}
}

// stageTwo builds one argument list per stage-2 command.
func stageTwo(t *testing.T, b Builder) map[Name][]string {
	t.Helper()
	build := func(argv []string, err error) []string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return argv
	}
	command := func(c Command, err error) []string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return c.Argv
	}
	return map[Name][]string{
		MessagesMove:       build(b.Move("Archive", id1, id2)),
		MessagesLabel:      build(b.Label("Receipts", id1, id2)),
		MessagesUnlabel:    build(b.Unlabel("Receipts", id1, id2)),
		MessagesMarkRead:   build(b.MarkRead(id1, id2)),
		MessagesMarkUnread: build(b.MarkUnread(id1, id2)),
		MessagesTrash:      build(b.Trash(id1, id2)),
		MessagesSend: command(b.Send(SendSpec{From: "me@example.test", To: []string{"a@example.test", "b@example.test"}, CC: []string{"c@example.test"},
			BCC: []string{"d@example.test"}, Subject: "Hello", Body: "the body", Attach: []string{"/data/one.txt", "two.txt"}})),
		MessagesReply: command(b.Reply(refID, ReplySpec{From: "me@example.test", Body: "the body", Attach: []string{"/data/one.txt"}, Everyone: true})),
	}
}

// withCommon is the argument list of a stage-2 command of the profile
// "test-profile": the words, the common flags, then the rest.
func withCommon(words string, rest ...string) []string {
	return withApp("messages", words, rest...)
}

// withApp is withCommon for a command of another group of the mail app.
func withApp(group, words string, rest ...string) []string {
	argv := append([]string{"mail", group}, strings.Fields(words)...)
	argv = append(argv, "--output=json", "--quiet=true", "--no-input=true", "--no-log=true", "--profile=test-profile")
	return append(argv, rest...)
}

func TestExactArgv(t *testing.T) {
	b := Builder{Profile: "test-profile"}
	want := map[Name][]string{
		MessagesList: {"mail", "messages", "list", "--output=json", "--quiet=true", "--no-input=true", "--no-log=true", "--profile=test-profile",
			"--folder=inbox", "--from=a@example.test", "--keyword=invoice", "--after=2026-01-01", "--before=2026-02-01", "--unread=true", "--limit=10", "--page=2"},
		MessagesGet: {"mail", "messages", "get", "--output=json", "--quiet=true", "--no-input=true", "--no-log=true", "--profile=test-profile",
			"--dry-run=true", "--", "MSGREF"},
		MessagesBodyText: {"mail", "messages", "get", "--output=text", "--quiet=true", "--no-input=true", "--no-log=true", "--profile=test-profile",
			"--render=text", "--body-only=true", "--dry-run=true", "--", "MSGREF"},
		FoldersList:   {"mail", "settings", "folders", "list", "--output=json", "--quiet=true", "--no-input=true", "--no-log=true", "--profile=test-profile"},
		LabelsList:    {"mail", "settings", "labels", "list", "--output=json", "--quiet=true", "--no-input=true", "--no-log=true", "--profile=test-profile"},
		AddressesList: {"mail", "settings", "addresses", "list", "--output=json", "--quiet=true", "--no-input=true", "--no-log=true", "--profile=test-profile"},
		AttachmentDownload: {"mail", "messages", "attachments", "download", "--output=json", "--quiet=true", "--no-input=true", "--no-log=true", "--profile=test-profile",
			"--dest-dir=/data/out", "--", "MSGREF", "ATTREF"},
		MessagesMove:       withCommon("move", "--into=Archive", "--", id1, id2),
		MessagesLabel:      withCommon("label", "--label=Receipts", "--", id1, id2),
		MessagesUnlabel:    withCommon("unlabel", "--label=Receipts", "--", id1, id2),
		MessagesMarkRead:   withCommon("mark read", "--", id1, id2),
		MessagesMarkUnread: withCommon("mark unread", "--", id1, id2),
		MessagesTrash:      withCommon("trash", "--", id1, id2),
		MessagesSend: withCommon("send", "--from=me@example.test", "--to=a@example.test", "--to=b@example.test", "--cc=c@example.test", "--bcc=d@example.test",
			"--subject=Hello", "--body=-", "--attach=/data/one.txt", "--attach=two.txt"),
		MessagesReply: withCommon("reply", "--from=me@example.test", "--body=-", "--html=false", "--attach=/data/one.txt", "--everyone=true", "--", refID),
		DraftsCreate: withApp("drafts", "create", "--from=me@example.test", "--to=a@example.test", "--to=b@example.test", "--cc=c@example.test", "--bcc=d@example.test",
			"--subject=Hello", "--body=-", "--attach=/data/one.txt", "--attach=two.txt"),
		MessagesReplyDraft: withCommon("reply", "--from=me@example.test", "--body=-", "--html=false", "--attach=/data/one.txt", "--everyone=true", "--draft=true", "--", refID),
		DraftsSend:         withApp("drafts", "send", "--", id1),
		FiltersList:        withApp("settings", "filters list"),
		FiltersGet:         withApp("settings", "filters get", "--", id1),
		FiltersCreate: withApp("settings", "filters create", "--name=Receipts", "--match=any", "--if=subject contains invoice", "--if=sender not is a@example.test",
			"--if=attachments contains", "--into=Archive", "--label=Accounting", "--label=Tax", "--mark-read=true", "--star=true"),
		FiltersUpdate:  withApp("settings", "filters update", "--name=Receipts 2", "--match=all", "--if=recipient ends @example.test", "--label=Accounting", "--", id1),
		FiltersEnable:  withApp("settings", "filters enable", "--", id1, id2),
		FiltersDisable: withApp("settings", "filters disable", "--", id1, id2),
		FiltersReorder: withApp("settings", "filters reorder", "--", id2, id1),
		FiltersApply:   withApp("settings", "filters apply", "--", id1),
		DraftsUpdate: withApp("drafts", "update", "--from=me@example.test", "--to=a@example.test", "--to=b@example.test", "--cc=c@example.test", "--bcc=d@example.test",
			"--subject=Hello", "--body=-", "--html=false", "--attach=/data/one.txt", "--detach=old.txt", "--detach="+id2, "--no-signature=true", "--", id1),
		FiltersCreateSieve: withApp("settings", "filters create", "--name=Reply", "--sieve=-"),
		FiltersUpdateSieve: withApp("settings", "filters update", "--name=Reply 2", "--sieve=-", "--", id1),
	}
	got := every(t, b)
	if len(got) != len(want) {
		t.Fatalf("%d argument lists, want %d", len(got), len(want))
	}
	for name, w := range want {
		if !slices.Equal(got[name], w) {
			t.Errorf("%s:\n got %q\nwant %q", name, got[name], w)
		}
	}
}

func TestNoProfileMeansNoProfileFlag(t *testing.T) {
	for name, argv := range every(t, Builder{}) {
		for _, a := range argv {
			if strings.HasPrefix(a, "--profile") {
				t.Errorf("%s: %q without a profile", name, a)
			}
		}
	}
}

func TestListLeavesOutWhatIsNotAsked(t *testing.T) {
	argv, err := Builder{}.List(ListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"mail", "messages", "list", "--output=json", "--quiet=true", "--no-input=true", "--no-log=true"}
	if !slices.Equal(argv, want) {
		t.Errorf("got %q, want %q", argv, want)
	}
	// Each filter alone, so a filter cannot hide behind another.
	for name, c := range map[string]struct {
		f    ListFilter
		flag string
	}{
		"folder": {ListFilter{Folder: "x"}, "--folder=x"}, "from": {ListFilter{From: "x"}, "--from=x"},
		"keyword": {ListFilter{Keyword: "x"}, "--keyword=x"}, "after": {ListFilter{After: "x"}, "--after=x"},
		"before": {ListFilter{Before: "x"}, "--before=x"}, "unread": {ListFilter{Unread: true}, "--unread=true"},
		"limit": {ListFilter{Limit: 1}, "--limit=1"}, "page": {ListFilter{Page: 1}, "--page=1"},
	} {
		argv, err := Builder{}.List(c.f)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(argv[len(want):], []string{c.flag}) {
			t.Errorf("%s: extra flags %q, want only %q", name, argv[len(want):], c.flag)
		}
	}
}

func TestDryRunIsOnEveryMessageGetAndNowhereElse(t *testing.T) {
	for name, argv := range every(t, Builder{Profile: "p"}) {
		has := slices.Contains(argv, "--dry-run=true")
		isGet := name == MessagesGet || name == MessagesBodyText
		if has != isGet {
			t.Errorf("%s: --dry-run present = %v, want %v (%q)", name, has, isGet, argv)
		}
		for _, a := range argv {
			if (a == "--dry-run" || strings.HasPrefix(a, "--dry-run=")) && a != "--dry-run=true" {
				t.Errorf("%s: %q is not the one spelling of the flag", name, a)
			}
		}
		if got := argv[:3]; isGet && !slices.Equal(got, []string{"mail", "messages", "get"}) {
			t.Errorf("%s: a get that is not a get: %q", name, got)
		}
	}
}

func TestDownloadAlwaysHasADestinationDirectoryAndNeverForces(t *testing.T) {
	argv, err := Builder{}.Download("m", "a", "/data/out")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(argv, "--dest-dir=/data/out") {
		t.Errorf("no --dest-dir in %q", argv)
	}
	for _, a := range argv {
		name, _, _ := strings.Cut(a, "=")
		switch name {
		case "--force", "--dest", "-f", "--yes", "-y", "--dry-run", "--confirm":
			t.Errorf("forbidden flag %q in %q", a, argv)
		}
	}
	for name, c := range map[string][3]string{"message": {"", "a", "/d"}, "attachment": {"m", "", "/d"}, "directory": {"m", "a", ""}} {
		if argv, err := (Builder{}).Download(c[0], c[1], c[2]); err == nil || argv != nil {
			t.Errorf("an empty %s must be refused, got %q, %v", name, argv, err)
		}
	}
}

func TestGetRefusesAnEmptyReference(t *testing.T) {
	if argv, err := (Builder{}).Get(""); err == nil || argv != nil {
		t.Errorf("Get: %q, %v", argv, err)
	}
	if argv, err := (Builder{}).BodyText(""); err == nil || argv != nil {
		t.Errorf("BodyText: %q, %v", argv, err)
	}
}

func TestListRefusesNegativeNumbers(t *testing.T) {
	for _, f := range []ListFilter{{Limit: -1}, {Page: -1}} {
		if argv, err := (Builder{}).List(f); err == nil || argv != nil {
			t.Errorf("%+v: %q, %v", f, argv, err)
		}
	}
}

// Values are data: one argument each, with no shell and no way to become a flag.
func TestHostileValuesStayOneArgumentAfterTheirFlagOrTheSeparator(t *testing.T) {
	hostile := []string{"--force", "-y", "--dest=/etc", "a b; rm -rf ~", "$(id)", "`id`", "x\ny", "--", ""}
	for _, h := range hostile[:len(hostile)-1] {
		argv, err := Builder{}.Get(h)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(argv); argv[n-2] != "--" || argv[n-1] != h {
			t.Errorf("%q: the value is not alone after --: %q", h, argv)
		}
		if slices.Index(argv, "--") != len(argv)-2 {
			t.Errorf("%q: another separator, or one in the wrong place: %q", h, argv)
		}
		list, err := Builder{}.List(ListFilter{From: h, Keyword: h, Folder: h})
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range list[3:] {
			if strings.HasPrefix(a, "--") && !slices.Contains([]string{"--output=json", "--quiet=true", "--no-input=true", "--no-log=true", "--from=" + h, "--keyword=" + h, "--folder=" + h}, a) {
				t.Errorf("%q: the value made a flag of its own: %q in %q", h, a, list)
			}
		}
		if slices.Contains(list, "--") {
			t.Errorf("%q: a list has no positional values, but has a separator: %q", h, list)
		}
		dl, err := Builder{}.Download(h, h, "/d")
		if err != nil {
			t.Fatal(err)
		}
		if n := len(dl); dl[n-3] != "--" || dl[n-2] != h || dl[n-1] != h {
			t.Errorf("%q: download values not after the separator: %q", h, dl)
		}
	}
}

func TestCommonFlagsAreOnEveryCommand(t *testing.T) {
	for name, argv := range every(t, Builder{Profile: "p"}) {
		for _, f := range []string{"--quiet=true", "--no-input=true", "--no-log=true", "--profile=p"} {
			if !slices.Contains(argv, f) {
				t.Errorf("%s: no %s in %q", name, f, argv)
			}
		}
		var outputs []string
		for _, a := range argv {
			if strings.HasPrefix(a, "--output=") {
				outputs = append(outputs, a)
			}
		}
		want := "--output=json"
		if name == MessagesBodyText {
			want = "--output=text"
		}
		if !slices.Equal(outputs, []string{want}) {
			t.Errorf("%s: outputs %q, want only %s", name, outputs, want)
		}
	}
}

// The command map holds exactly the seven read commands, the eight stage-2
// commands, the three of stage 3, the eight filter commands of stage 5, the one
// of stage 6 and the two filters made from a script, all in the mail app.
func TestTheCommandMapIsTheKnownListAndNothingElse(t *testing.T) {
	got := map[string]bool{}
	for name, p := range Paths() {
		got[string(name)+"="+strings.Join(p, " ")] = true
	}
	want := []string{
		"messages-list=mail messages list",
		"messages-get=mail messages get",
		"messages-body-text=mail messages get",
		"folders-list=mail settings folders list",
		"labels-list=mail settings labels list",
		"addresses-list=mail settings addresses list",
		"attachment-download=mail messages attachments download",
		"messages-move=mail messages move",
		"messages-label=mail messages label",
		"messages-unlabel=mail messages unlabel",
		"messages-mark-read=mail messages mark read",
		"messages-mark-unread=mail messages mark unread",
		"messages-trash=mail messages trash",
		"messages-send=mail messages send",
		"messages-reply=mail messages reply",
		"drafts-create=mail drafts create",
		"messages-reply-draft=mail messages reply",
		"drafts-send=mail drafts send",
		"filters-list=mail settings filters list",
		"filters-get=mail settings filters get",
		"filters-create=mail settings filters create",
		"filters-update=mail settings filters update",
		"filters-enable=mail settings filters enable",
		"filters-disable=mail settings filters disable",
		"filters-reorder=mail settings filters reorder",
		"filters-apply=mail settings filters apply",
		"drafts-update=mail drafts update",
		"filters-create-sieve=mail settings filters create",
		"filters-update-sieve=mail settings filters update",
	}
	if len(got) != len(want) {
		t.Fatalf("the map has %d commands, want %d: %v", len(got), len(want), got)
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("missing %s", w)
		}
	}
	for _, problem := range mapProblems(Paths()) {
		t.Error(problem)
	}
}

// filterVerbs are the only commands of "settings filters" in the map: there is no
// delete.
var filterVerbs = []string{"list", "get", "create", "update", "enable", "disable", "reorder", "apply"}

// mapProblems lists what is wrong with a command map: a command that is not in
// the mail app, a forbidden command word, a settings command that is not one of
// the three lists or one of the eight filter commands, or a drafts command other
// than create, send and update.
func mapProblems(paths map[Name][]string) []string {
	forbidden := []string{"delete", "empty", "forward", "star", "unstar", "update", "unschedule", "unsubscribe", "receipt", "export", "watch", "copy",
		"legitimate", "phishing", "reorder", "set", "account", "api", "calendar", "contacts", "drive", "pass", "meet", "index", "uninstall"}
	var out []string
	for name, p := range paths {
		if p[0] != "mail" {
			out = append(out, fmt.Sprintf("%s: not in the mail app: %q", name, p))
		}
		filter := len(p) == 4 && p[1] == "settings" && p[2] == "filters" && slices.Contains(filterVerbs, p[3])
		draftUpdate := slices.Equal(p, []string{"mail", "drafts", "update"})
		for i, word := range p {
			// "update" and "reorder" are words of the filter commands, "update" of drafts update too, and of nothing else.
			if i > 0 && slices.Contains(forbidden, word) && !(filter && (word == "update" || word == "reorder")) && !(draftUpdate && word == "update") {
				out = append(out, fmt.Sprintf("%s: %q is a forbidden command word in %q", name, word, p))
			}
		}
		if len(p) > 1 && p[1] == "settings" && !filter && (len(p) != 4 || p[3] != "list") {
			out = append(out, fmt.Sprintf("%s: a settings command that is not one of the three lists or one of the filter commands: %q", name, p))
		}
		// "create" is allowed only as drafts create, and "drafts" only with create, send and update.
		if len(p) > 1 && p[1] == "drafts" && (len(p) != 3 || (p[2] != "create" && p[2] != "send" && p[2] != "update")) {
			out = append(out, fmt.Sprintf("%s: a drafts command other than create, send and update: %q", name, p))
		}
		if slices.Contains(p, "create") && !slices.Equal(p, []string{"mail", "drafts", "create"}) && !(filter && p[3] == "create") {
			out = append(out, fmt.Sprintf("%s: a create that is not drafts create or filters create: %q", name, p))
		}
		if slices.Contains(p, "draft") {
			out = append(out, fmt.Sprintf("%s: the word draft is not a command word: %q", name, p))
		}
	}
	return out
}

// The check of the map is not a formality: it finds every command the operator
// ruled out, in any place of the map.
func TestTheMapCheckFailsForADeleteAnyOtherDraftsCommandOrASettingThatIsNotAList(t *testing.T) {
	for _, bad := range [][]string{
		{"mail", "drafts", "delete"}, {"mail", "drafts", "list"}, {"mail", "drafts"}, {"mail", "drafts", "send", "now"}, {"mail", "drafts", "update", "x"},
		{"mail", "drafts", "create", "x"}, {"mail", "messages", "delete"}, {"mail", "messages", "empty"}, {"mail", "messages", "forward"},
		{"mail", "settings", "labels", "create"}, {"mail", "settings", "labels", "delete"}, {"mail", "settings", "folders", "set"}, {"mail", "settings"},
		{"mail", "settings", "labels"}, {"mail", "labels", "create"}, {"mail", "messages", "draft"}, {"calendar", "events", "list"},
		{"mail", "settings", "filters", "delete"}, {"mail", "settings", "filters"}, {"mail", "settings", "filters", "list", "x"}, {"mail", "settings", "filters", "sieve"},
		{"mail", "settings", "labels", "update"}, {"mail", "settings", "labels", "reorder"}, {"mail", "messages", "update"}, {"mail", "drafts", "reorder"},
	} {
		if got := mapProblems(map[Name][]string{"x": bad}); len(got) == 0 {
			t.Errorf("%q passed the check of the map", bad)
		}
	}
	for _, ok := range [][]string{{"mail", "drafts", "create"}, {"mail", "drafts", "send"}, {"mail", "drafts", "update"}, {"mail", "messages", "reply"}, {"mail", "settings", "labels", "list"},
		{"mail", "settings", "filters", "list"}, {"mail", "settings", "filters", "update"}, {"mail", "settings", "filters", "reorder"}, {"mail", "settings", "filters", "create"}} {
		if got := mapProblems(map[Name][]string{"x": ok}); len(got) != 0 {
			t.Errorf("%q: %v", ok, got)
		}
	}
}

// The five commands that change messages take ids and nothing else: before the
// separator every argument after the command words is --name=value with a name on
// the allow-list (the common flags, the profile and the one target flag), and
// after it come the ids and nothing more, whatever the values are.
func TestTheFiveMailboxCommandsEmitOnlyTheirOwnFlagsAndNeverAFilterOrAYes(t *testing.T) {
	allowed := []string{"--output", "--quiet", "--no-input", "--no-log", "--profile", "--into", "--label"}
	hostile := []string{"--yes", "-y", "--all", "--unread=true", "--from=x", "--older-than=1d", "--dry-run=true", "--", "-", "--limit=1", "--force"}
	// A flag-like value as a folder or a label is one argument after its flag, and as an
	// id (it must be a full id) it is one argument after the separator.
	n := 0
	for _, profile := range []string{"", "p", "--yes"} {
		b := Builder{Profile: profile}
		for _, h := range hostile {
			ids := []string{id(h), id1}
			for name, build := range map[Name]func() ([]string, error){
				MessagesMove:       func() ([]string, error) { return b.Move(h, ids...) },
				MessagesLabel:      func() ([]string, error) { return b.Label(h, ids...) },
				MessagesUnlabel:    func() ([]string, error) { return b.Unlabel(h, ids...) },
				MessagesMarkRead:   func() ([]string, error) { return b.MarkRead(ids...) },
				MessagesMarkUnread: func() ([]string, error) { return b.MarkUnread(ids...) },
				MessagesTrash:      func() ([]string, error) { return b.Trash(ids...) },
			} {
				argv, err := build()
				if err != nil {
					t.Fatalf("%s %q: %v", name, h, err)
				}
				n++
				sep := slices.Index(argv, "--")
				words := Paths()[name]
				if sep < len(words) || !slices.Equal(argv[:len(words)], words) || !slices.Equal(argv[sep+1:], ids) {
					t.Errorf("%s %q: not the words, the flags, one separator and exactly the ids: %q", name, h, argv)
					continue
				}
				for _, a := range argv[len(words):sep] {
					flag, _, ok := strings.Cut(a, "=")
					if !ok || !slices.Contains(allowed, flag) {
						t.Errorf("%s %q: %q is not an allowed flag with a value: %q", name, h, a, argv)
					}
				}
			}
		}
	}
	if n != 3*len(hostile)*6 {
		t.Errorf("%d argument lists were checked", n)
	}
}

func TestTheMailboxCommandsRefuseNoIdsAnEmptyIdAndAnEmptyTarget(t *testing.T) {
	b := Builder{}
	for name, got := range map[string]func() ([]string, error){
		"move without ids":     func() ([]string, error) { return b.Move("Archive") },
		"move an empty id":     func() ([]string, error) { return b.Move("Archive", id1, "") },
		"move to no folder":    func() ([]string, error) { return b.Move("", id1) },
		"label without ids":    func() ([]string, error) { return b.Label("L") },
		"label an empty id":    func() ([]string, error) { return b.Label("L", "") },
		"label no label":       func() ([]string, error) { return b.Label("", id1) },
		"unlabel without ids":  func() ([]string, error) { return b.Unlabel("L") },
		"unlabel an empty id":  func() ([]string, error) { return b.Unlabel("L", "") },
		"unlabel no label":     func() ([]string, error) { return b.Unlabel("", id1) },
		"mark read no ids":     func() ([]string, error) { return b.MarkRead() },
		"mark read empty id":   func() ([]string, error) { return b.MarkRead("") },
		"mark unread no ids":   func() ([]string, error) { return b.MarkUnread() },
		"mark unread empty id": func() ([]string, error) { return b.MarkUnread("") },
		"trash without ids":    func() ([]string, error) { return b.Trash() },
		"trash an empty id":    func() ([]string, error) { return b.Trash(id1, "") },
	} {
		if argv, err := got(); !errors.Is(err, ErrEmpty) || argv != nil {
			t.Errorf("%s: %q, %v", name, argv, err)
		}
	}
}

func TestTheMailboxCommandsAndReplyTakeOnlyFullIdsNeverTextTheBackendWouldSearchFor(t *testing.T) {
	b := Builder{}
	for _, ref := range []string{
		"Invoice", "invoice-2024", "a subject with spaces", "ID1", id1[:60], id1[:87], id1 + "A", strings.ToUpper(strings.Repeat("a", 32)), strings.Repeat("a", 21), strings.Repeat("a", 23),
		strings.Repeat("a", 33), strings.Repeat("a", 22) + "!", id1[:87] + "!=", "AAAAAAAA", "--yes", "-", "--",
	} {
		for name, got := range map[string]func() ([]string, error){
			"move":    func() ([]string, error) { return b.Move("Archive", id1, ref) },
			"label":   func() ([]string, error) { return b.Label("L", ref, id1) },
			"unlabel": func() ([]string, error) { return b.Unlabel("L", ref) },
			"read":    func() ([]string, error) { return b.MarkRead(ref) },
			"unread":  func() ([]string, error) { return b.MarkUnread(ref) },
			"trash":   func() ([]string, error) { return b.Trash(ref) },
		} {
			if argv, err := got(); !errors.Is(err, ErrNotID) || argv != nil {
				t.Errorf("%s %q: %q, %v", name, ref, argv, err)
			}
		}
		if c, err := b.Reply(ref, ReplySpec{Body: "b"}); !errors.Is(err, ErrNotID) || c.Argv != nil {
			t.Errorf("reply to %q: %+v, %v", ref, c, err)
		}
	}
	// The three forms of a full id the backend knows.
	for _, ref := range []string{id1, strings.Repeat("a", 22), strings.Repeat("A-_", 7) + "A", strings.Repeat("a1", 16), "-" + strings.Repeat("A", 85) + "=="} {
		if _, err := b.Trash(ref); err != nil {
			t.Errorf("%q: %v", ref, err)
		}
		if _, err := b.Reply(ref, ReplySpec{Body: "b"}); err != nil {
			t.Errorf("reply to %q: %v", ref, err)
		}
	}
}

func TestSendAndReplyRefuseWhatTheBackendWouldRefuseOrCannotMean(t *testing.T) {
	b := Builder{}
	ok := SendSpec{To: []string{"a@example.test"}, Subject: "s", Body: "b"}
	for name, c := range map[string]struct {
		m   SendSpec
		err error
	}{
		"no recipient":    {SendSpec{Subject: "s", Body: "b"}, ErrNoRecipient},
		"no subject":      {SendSpec{To: ok.To, Body: "b"}, ErrEmpty},
		"no body":         {SendSpec{To: ok.To, Subject: "s"}, ErrEmpty},
		"an empty to":     {SendSpec{To: []string{""}, Subject: "s", Body: "b"}, ErrEmpty},
		"an empty cc":     {SendSpec{To: ok.To, CC: []string{""}, Subject: "s", Body: "b"}, ErrEmpty},
		"an empty bcc":    {SendSpec{To: ok.To, BCC: []string{""}, Subject: "s", Body: "b"}, ErrEmpty},
		"an empty attach": {SendSpec{To: ok.To, Subject: "s", Body: "b", Attach: []string{""}}, ErrEmpty},
	} {
		got, err := b.Send(c.m)
		if !errors.Is(err, c.err) || got.Argv != nil || got.Stdin != "" {
			t.Errorf("send, %s: %+v, %v", name, got, err)
		}
	}
	// only a Cc or only a Bcc is a recipient
	for _, m := range []SendSpec{{CC: []string{"a@example.test"}, Subject: "s", Body: "b"}, {BCC: []string{"a@example.test"}, Subject: "s", Body: "b"}} {
		if _, err := b.Send(m); err != nil {
			t.Errorf("%+v: %v", m, err)
		}
	}
	for name, c := range map[string]struct {
		ref string
		r   ReplySpec
	}{
		"no reference": {"", ReplySpec{Body: "b"}}, "no body": {refID, ReplySpec{}}, "an empty attach": {refID, ReplySpec{Body: "b", Attach: []string{""}}},
	} {
		if got, err := b.Reply(c.ref, c.r); !errors.Is(err, ErrEmpty) || got.Argv != nil || got.Stdin != "" {
			t.Errorf("reply, %s: %+v, %v", name, got, err)
		}
	}
}

func TestPathsReturnsACopy(t *testing.T) {
	p := Paths()
	p[MessagesList][0] = "calendar"
	delete(p, MessagesGet)
	if Paths()[MessagesList][0] != "mail" || len(Paths()) != 29 {
		t.Error("changing the copy changed the map")
	}
}

func TestFlagsListsTheFlagsBeforeTheSeparator(t *testing.T) {
	got := Flags([]string{"mail", "messages", "get", "--output=json", "--dry-run=true", "--", "--force", "--x=1"})
	want := []string{"--output", "--dry-run"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// The edges of each character class and of each length, so that the rule is the
// backend's and not a looser or a stricter one.
func TestTheFullIdRuleHasTheBackendsEdges(t *testing.T) {
	for _, c := range []struct {
		name string
		id   string
		want bool
	}{
		{"60 with padding", strings.Repeat("A", 58) + "==", true},
		{"59 with padding", strings.Repeat("A", 57) + "==", false},
		{"60 without padding", strings.Repeat("A", 60), false},
		{"60 with one =", strings.Repeat("A", 59) + "=", false},
		{"22", strings.Repeat("A", 22), true},
		{"21", strings.Repeat("A", 21), false},
		{"23", strings.Repeat("A", 23), false},
		{"32 lower", strings.Repeat("a", 32), true},
		{"31 lower", strings.Repeat("a", 31), false},
		{"33 lower", strings.Repeat("a", 33), false},
		{"32 with a capital", strings.Repeat("a", 31) + "A", false},
		{"32 with a dash", strings.Repeat("a", 31) + "-", false},
	} {
		if got := fullID(c.id); got != c.want {
			t.Errorf("%s: fullID = %v", c.name, got)
		}
	}
	// Every character of the URL-safe alphabet is accepted at the 22 and 88 lengths; the
	// characters next to its ranges in ASCII are not.
	for _, ch := range "AZaz09-_" {
		if !fullID(strings.Repeat(string(ch), 22)) || !fullID(strings.Repeat(string(ch), 86)+"==") {
			t.Errorf("%q was refused in an id", ch)
		}
	}
	for _, ch := range "@[`{/:+ \n" {
		if fullID(strings.Repeat("A", 21)+string(ch)) || fullID(strings.Repeat("A", 85)+string(ch)+"==") {
			t.Errorf("%q was accepted in an id", ch)
		}
	}
	for _, ch := range "az09" {
		if !fullID(strings.Repeat("a", 31) + string(ch)) {
			t.Errorf("%q was refused in a 32-character id", ch)
		}
	}
	for _, ch := range "`{/:@[-_" {
		if fullID(strings.Repeat("a", 31) + string(ch)) {
			t.Errorf("%q was accepted in a 32-character id", ch)
		}
	}
}
