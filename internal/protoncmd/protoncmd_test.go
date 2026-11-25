package protoncmd

import (
	"slices"
	"strings"
	"testing"
)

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
	return map[Name][]string{
		MessagesList: list, MessagesGet: get, MessagesBodyText: text,
		FoldersList: b.Folders(), LabelsList: b.Labels(), AddressesList: b.Addresses(), AttachmentDownload: dl,
	}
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

// The command map holds exactly the stage-1 commands, all in the mail app, and
// none that changes anything.
func TestTheCommandMapIsTheStageOneListAndNothingElse(t *testing.T) {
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
	}
	if len(got) != len(want) {
		t.Fatalf("the map has %d commands, want %d: %v", len(got), len(want), got)
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("missing %s", w)
		}
	}
	forbidden := []string{"delete", "empty", "trash", "send", "reply", "forward", "move", "label", "unlabel", "mark", "star", "unstar", "update",
		"create", "reorder", "set", "export", "watch", "drafts", "unsubscribe", "account", "api", "calendar", "contacts", "drive", "pass", "meet", "index", "uninstall"}
	for name, p := range Paths() {
		if p[0] != "mail" {
			t.Errorf("%s: not in the mail app: %q", name, p)
		}
		for i, word := range p {
			if i == 0 {
				continue
			}
			if slices.Contains(forbidden, word) {
				t.Errorf("%s: %q is a forbidden command word in %q", name, word, p)
			}
		}
		if p[1] == "settings" && p[len(p)-1] != "list" {
			t.Errorf("%s: a settings command that is not a list: %q", name, p)
		}
	}
}

func TestPathsReturnsACopy(t *testing.T) {
	p := Paths()
	p[MessagesList][0] = "calendar"
	delete(p, MessagesGet)
	if Paths()[MessagesList][0] != "mail" || len(Paths()) != 7 {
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
