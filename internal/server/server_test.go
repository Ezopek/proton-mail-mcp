package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ezopek/proton-mail-mcp/internal/backendlock"
	"github.com/Ezopek/proton-mail-mcp/internal/fakebackend"
	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/server"
)

// recordedSet is the set recorded on the test account for the pinned version.
func recordedSet(t *testing.T) string {
	t.Helper()
	lock, err := backendlock.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join("..", "..", "testdata", "backend", lock.Tag, "recorded", "fixtures")
}

// connect starts the server over the fake and returns a client session on it.
func connect(t *testing.T, f *fakebackend.Fake, dir string) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.New(server.Config{Exe: f.Exe, Profile: "test", DownloadDir: dir}).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) (text string, isError bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	if len(res.Content) == 0 {
		t.Fatalf("%s: empty result", tool)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok || tc.Text == "" {
		t.Fatalf("%s: no text in the result: %#v", tool, res.Content)
	}
	return tc.Text, res.IsError
}

func ok(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) string {
	t.Helper()
	text, isErr := call(t, cs, tool, args)
	if isErr {
		t.Fatalf("%s: tool error: %s", tool, text)
	}
	return text
}

func wantError(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any, contains ...string) {
	t.Helper()
	text, isErr := call(t, cs, tool, args)
	if !isErr {
		t.Fatalf("%s %v: not a tool error: %s", tool, args, text)
	}
	for _, c := range contains {
		if !strings.Contains(text, c) {
			t.Errorf("%s %v: error %q lacks %q", tool, args, text, c)
		}
	}
}

func decode(t *testing.T, text string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatalf("not a JSON object: %v\n%s", err, text)
	}
	return m
}

func TestTheServerExposesExactlyTheToolsWithFlatSchemas(t *testing.T) {
	cs := connect(t, fakebackend.New(t), t.TempDir())
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// name -> property -> JSON type
	want := map[string]map[string]string{
		"list_messages": {"folder": "string", "from": "string", "keyword": "string", "unread": "boolean",
			"after": "string", "before": "string", "limit": "integer", "page": "integer"},
		"get_message":          {"id": "string", "render": "string"},
		"list_folders_labels":  {},
		"list_addresses":       {},
		"download_attachments": {"id": "string", "names": "array"},
		"move_messages":        {"ids": "array", "into": "string"},
		"add_label":            {"ids": "array", "label": "string"},
		"remove_label":         {"ids": "array", "label": "string"},
		"mark_messages":        {"ids": "array", "state": "string"},
		"trash_messages":       {"ids": "array"},
		"send_message": {"from": "string", "to": "array", "cc": "array", "bcc": "array", "subject": "string",
			"body": "string", "attachments": "array"},
		"reply_to_message": {"id": "string", "body": "string", "from": "string", "all": "boolean", "attachments": "array"},
		"save_draft": {"from": "string", "to": "array", "cc": "array", "bcc": "array", "subject": "string",
			"body": "string", "attachments": "array", "no_signature": "boolean"},
		"save_reply_draft": {"id": "string", "body": "string", "from": "string", "all": "boolean", "attachments": "array", "no_signature": "boolean"},
		"update_draft": {"id": "string", "from": "string", "to": "array", "cc": "array", "bcc": "array", "subject": "string",
			"body": "string", "attachments": "array", "remove_attachments": "array"},
		"send_draft":   {"id": "string"},
		"list_filters": {},
		"get_filter":   {"id": "string"},
		"create_filter": {"name": "string", "match": "string", "conditions": "array", "into": "string", "labels": "array",
			"mark_read": "boolean", "star": "boolean"},
		"update_filter": {"id": "string", "name": "string", "match": "string", "conditions": "array", "into": "string",
			"labels": "array", "mark_read": "boolean", "star": "boolean"},
		"enable_filters": {"ids": "array"}, "disable_filters": {"ids": "array"},
		"reorder_filters": {"ids": "array"}, "apply_filters": {"ids": "array"},
		"create_sieve_filter": {"name": "string", "sieve": "string"},
		"update_filter_sieve": {"id": "string", "sieve": "string", "name": "string"},
	}
	required := map[string][]string{
		"get_message": {"id"}, "download_attachments": {"id"},
		"move_messages": {"ids", "into"}, "add_label": {"ids", "label"}, "remove_label": {"ids", "label"},
		"mark_messages": {"ids", "state"}, "trash_messages": {"ids"},
		"send_message": {"body", "subject"}, "reply_to_message": {"body", "id"},
		"save_draft": {"body", "subject"}, "save_reply_draft": {"body", "id"}, "update_draft": {"id"}, "send_draft": {"id"},
		"get_filter": {"id"}, "create_filter": {"conditions", "name"}, "update_filter": {"conditions", "id"},
		"create_sieve_filter": {"name", "sieve"}, "update_filter_sieve": {"id", "sieve"},
		"enable_filters": {"ids"}, "disable_filters": {"ids"}, "reorder_filters": {"ids"}, "apply_filters": {"ids"},
	}
	readOnly := map[string]bool{"list_messages": true, "get_message": true, "list_folders_labels": true, "list_addresses": true,
		"list_filters": true, "get_filter": true}
	got := map[string]bool{}
	for _, tool := range list.Tools {
		got[tool.Name] = true
		props, ok := want[tool.Name]
		if !ok {
			t.Errorf("unexpected tool %q", tool.Name)
			continue
		}
		raw, _ := json.Marshal(tool.InputSchema)
		var s struct {
			Type       string                     `json:"type"`
			Properties map[string]map[string]any  `json:"properties"`
			Required   []string                   `json:"required"`
			Additional json.RawMessage            `json:"additionalProperties"`
			Defs       map[string]json.RawMessage `json:"$defs"`
		}
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatal(err)
		}
		if s.Type != "object" || string(s.Additional) != "false" || len(s.Defs) != 0 {
			t.Errorf("%s: schema is not a closed flat object: %s", tool.Name, raw)
		}
		gotProps := map[string]string{}
		for name, p := range s.Properties {
			gotProps[name] = jsonType(p["type"])
			if p["description"] == "" || p["description"] == nil {
				t.Errorf("%s.%s has no description", tool.Name, name)
			}
		}
		if !reflect.DeepEqual(gotProps, props) {
			t.Errorf("%s: properties %v, want %v", tool.Name, gotProps, props)
		}
		slices.Sort(s.Required)
		if !slices.Equal(s.Required, required[tool.Name]) {
			t.Errorf("%s: required %v, want %v", tool.Name, s.Required, required[tool.Name])
		}
		if tool.Annotations == nil || tool.Annotations.ReadOnlyHint != readOnly[tool.Name] {
			t.Errorf("%s: read-only annotation is wrong: %+v", tool.Name, tool.Annotations)
		}
	}
	if len(got) != len(want) || len(list.Tools) != len(want) {
		t.Errorf("tools are %v, want %d of %v", got, len(want), want)
	}
	// No tool takes a command, a provider or a place to write. Only a message to send, to save as a draft or to change
	// takes paths, in "attachments", and they are read, never written.
	for name, props := range want {
		for p := range props {
			switch p {
			case "provider", "path", "dir", "dest", "dest_dir", "command", "force", "profile":
				t.Errorf("%s has a parameter %q", name, p)
			}
		}
	}
}

func TestTheReadToolsAnswerFromTheRecordedFixtures(t *testing.T) {
	f := fakebackend.NewFromSet(t, recordedSet(t))
	cs := connect(t, f, t.TempDir())

	inbox := decode(t, ok(t, cs, "list_messages", map[string]any{"limit": 5}))
	if inbox["count"] != float64(5) || len(inbox["messages"].([]any)) != 5 {
		t.Errorf("inbox = %v", inbox)
	}
	search := decode(t, ok(t, cs, "list_messages", map[string]any{"folder": "all", "keyword": "invoice", "unread": true, "limit": 5}))
	if search["count"] != float64(0) || search["has_more"] != false {
		t.Errorf("search = %v", search)
	}
	fl := decode(t, ok(t, cs, "list_folders_labels", nil))
	if _, ok := fl["folders"].(map[string]any)["folders"]; !ok {
		t.Errorf("folders missing: %v", fl)
	}
	if _, ok := fl["labels"].(map[string]any); !ok {
		t.Errorf("labels missing: %v", fl)
	}
	addr := decode(t, ok(t, cs, "list_addresses", nil))
	if a := addr["addresses"].([]any); len(a) != 1 || a[0].(map[string]any)["email"] != "user-1@example.test" {
		t.Errorf("addresses = %v", addr)
	}

	// Every start carries the profile and the flags that keep a run quiet and non-interactive.
	calls := f.Calls(t)
	if len(calls) != 5 {
		t.Fatalf("%d runs, want 5: %v", len(calls), calls)
	}
	for _, c := range calls {
		for _, flag := range []string{"--profile=test", "--output=json", "--quiet=true", "--no-input=true", "--no-log=true"} {
			if !slices.Contains(c.Argv, flag) {
				t.Errorf("%v lacks %s", c.Argv, flag)
			}
		}
	}
}

func TestGetMessageReadsTextOnlyWhenTheMessageIsHTML(t *testing.T) {
	f := fakebackend.NewFromSet(t, recordedSet(t))
	cs := connect(t, f, t.TempDir())
	runs := func() [][]string {
		var argvs [][]string
		for _, c := range f.Calls(t) {
			argvs = append(argvs, c.Argv)
		}
		return argvs
	}

	// text/plain: one run, the JSON as it is.
	plain := decode(t, ok(t, cs, "get_message", map[string]any{"id": "id-2"}))
	if plain["mime_type"] != "text/plain" || plain["body"] != "Synthetic message body." || len(runs()) != 1 {
		t.Errorf("plain = %v after %d runs", plain, len(runs()))
	}

	// text/html, default render: the second run reads the body as text.
	text := decode(t, ok(t, cs, "get_message", map[string]any{"id": "id-4"}))
	if text["body"] != "Synthetic message body." || text["subject"] != "name-2" || text["mime_type"] != "text/html" {
		t.Errorf("html read as text = %v", text)
	}
	r := runs()
	if len(r) != 3 || !slices.Contains(r[2], "--output=text") || !slices.Contains(r[2], "--render=text") || !slices.Contains(r[2], "--body-only=true") {
		t.Errorf("runs = %v, want a text read as the third", r)
	}

	// render=html: one run, no text read.
	before := len(runs())
	html := decode(t, ok(t, cs, "get_message", map[string]any{"id": "id-6", "render": "html"}))
	if html["mime_type"] != "text/html" || len(runs()) != before+1 {
		t.Errorf("html = %v after %d more runs", html, len(runs())-before)
	}
	// render=text spelled out is the default.
	ok(t, cs, "get_message", map[string]any{"id": "id-6", "render": "text"})

	wantError(t, cs, "get_message", map[string]any{"id": "id-6", "render": "pdf"}, "render")
	wantError(t, cs, "get_message", map[string]any{"id": ""}, "empty")
	wantError(t, cs, "get_message", map[string]any{}, "id")
}

// Every start of "messages get", the JSON read and the text read alike, carries
// --dry-run=true, and no other command does.
func TestEveryMessageReadRunsWithDryRunAndNothingElseDoes(t *testing.T) {
	f := fakebackend.NewFromSet(t, recordedSet(t))
	dir := t.TempDir()
	cs := connect(t, f, dir)
	for _, id := range []string{"id-2", "id-4", "id-6"} {
		ok(t, cs, "get_message", map[string]any{"id": id})
		ok(t, cs, "get_message", map[string]any{"id": id, "render": "html"})
	}
	if err := os.WriteFile(filepath.Join(dir, "name-8"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	ok(t, cs, "download_attachments", map[string]any{"id": "id-2"})
	ok(t, cs, "list_messages", map[string]any{"limit": 5})
	ok(t, cs, "list_folders_labels", nil)
	ok(t, cs, "list_addresses", nil)

	var gets, texts, others int
	for _, c := range f.Calls(t) {
		if !isMapped(c.Argv) {
			t.Errorf("a command outside the map: %v", c.Argv)
		}
		isGet := slices.Equal(c.Argv[:3], []string{"mail", "messages", "get"})
		dry := slices.Contains(c.Argv, "--dry-run=true")
		switch {
		case isGet && !dry:
			t.Errorf("a read of a message without --dry-run: %v", c.Argv)
		case !isGet && dry:
			t.Errorf("--dry-run on another command: %v", c.Argv)
		}
		switch {
		case !isGet:
			others++
		case slices.Contains(c.Argv, "--output=text"):
			texts++
		default:
			gets++
		}
	}
	// 6 JSON reads + 1 read for the download, 2 text reads (id-4 and id-6 as text),
	// and the download and the three lists.
	if gets != 7 || texts != 2 || others != 5 {
		t.Errorf("gets %d, texts %d, others %d", gets, texts, others)
	}
}

func argvOf(t *testing.T, build func(protoncmd.Builder) ([]string, error)) []string {
	t.Helper()
	argv, err := build(protoncmd.Builder{Profile: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return argv
}

func TestEveryFailureOfARunIsAToolError(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	var runs []fakebackend.Run
	type tc struct {
		id   string
		code int
		want string
	}
	var cases []tc
	add := func(id string, run fakebackend.Run, want string) {
		argv, err := b.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		run.Argv = argv
		runs = append(runs, run)
		cases = append(cases, tc{id: id, want: want})
	}
	for code, want := range map[int]string{
		1: "invalid use", 2: "not signed in", 3: "no such message", 4: "ambiguous", 5: "could not reach the server",
		6: "confirmation policy", 7: "internal error", 8: "unsupported", 9: "did not confirm", 130: "interrupted", 99: "unknown code",
	} {
		add(fmt.Sprint("exit-", code), fakebackend.Run{Stderr: "Error: boom\n", Exit: code}, want)
	}
	add("empty", fakebackend.Run{Stderr: "Error: nothing\n"}, "printed nothing")
	add("blank", fakebackend.Run{Stdout: " \n\t\n"}, "printed nothing")
	add("text", fakebackend.Run{Stdout: "Message not found\n"}, "not JSON")
	add("truncated", fakebackend.Run{Stdout: `{"id": `}, "not JSON")
	f := fakebackend.New(t, runs...)
	cs := connect(t, f, t.TempDir())
	for _, c := range cases {
		wantError(t, cs, "get_message", map[string]any{"id": c.id}, c.want)
		wantError(t, cs, "get_message", map[string]any{"id": c.id, "render": "html"}, c.want)
	}
	// The proton line is carried for a failed run, and the code of an exit is named.
	wantError(t, cs, "get_message", map[string]any{"id": "exit-7"}, "boom", "7")
	// A name the fake has not recorded fails with its own status (67), not an empty result.
	wantError(t, cs, "get_message", map[string]any{"id": "unrecorded"}, "67")
}

func TestEveryToolReturnsAToolErrorForAFailedRun(t *testing.T) {
	b := protoncmd.Builder{Profile: "test"}
	list := argvOf(t, func(b protoncmd.Builder) ([]string, error) { return b.List(protoncmd.ListFilter{Keyword: "x"}) })
	get := argvOf(t, func(b protoncmd.Builder) ([]string, error) { return b.Get("m-text") })
	getHTML := argvOf(t, func(b protoncmd.Builder) ([]string, error) { return b.Get("m-html") })
	text := argvOf(t, func(b protoncmd.Builder) ([]string, error) { return b.BodyText("m-html") })
	getBlank := argvOf(t, func(b protoncmd.Builder) ([]string, error) { return b.Get("m-blank") })
	textBlank := argvOf(t, func(b protoncmd.Builder) ([]string, error) { return b.BodyText("m-blank") })
	getAtt := argvOf(t, func(b protoncmd.Builder) ([]string, error) { return b.Get("m-att") })
	download := argvOf(t, func(b protoncmd.Builder) ([]string, error) { return b.Download("m-att", "a1", "/x") })
	const att = `{"attachments":[{"id":"a1","name":"a.txt","disposition":"attachment"}]}`
	f := fakebackend.New(t,
		fakebackend.Run{Argv: list, Stderr: "Error: no session\n", Exit: 2},
		fakebackend.Run{Argv: b.Folders(), Stderr: "Error: late\n", Exit: 5},
		fakebackend.Run{Argv: b.Labels(), Stdout: `{"labels":[]}`},
		fakebackend.Run{Argv: b.Addresses(), Stdout: "\n"},
		fakebackend.Run{Argv: get, Stdout: `{"mime_type":"text/plain","body":"x"}`},
		fakebackend.Run{Argv: getHTML, Stdout: `{"mime_type":"text/html","body":"<p>x</p>"}`},
		fakebackend.Run{Argv: text, Stderr: "Error: gone\n", Exit: 3},
		fakebackend.Run{Argv: getBlank, Stdout: `{"mime_type":"text/html","body":"<img src=x>"}`},
		fakebackend.Run{Argv: textBlank, Stdout: " \n"},
		fakebackend.Run{Argv: getAtt, Stdout: att},
		fakebackend.Run{Argv: download, Stderr: "Error: nope\n", Exit: 4},
	)
	cs := connect(t, f, t.TempDir())
	wantError(t, cs, "list_messages", map[string]any{"keyword": "x"}, "not signed in")
	wantError(t, cs, "list_folders_labels", nil, "could not reach")
	wantError(t, cs, "list_addresses", nil, "printed nothing")
	wantError(t, cs, "get_message", map[string]any{"id": "m-html"}, "no such message")  // the second read failed
	wantError(t, cs, "get_message", map[string]any{"id": "m-blank"}, "printed no text") // exit 0, nothing in the text read
	wantError(t, cs, "download_attachments", map[string]any{"id": "m-att"}, "ambiguous", "nope")
	wantError(t, cs, "download_attachments", map[string]any{"id": "unrecorded"}, "67")
}

func TestListMessagesRejectsWhatTheBuilderRejects(t *testing.T) {
	cs := connect(t, fakebackend.New(t), t.TempDir())
	wantError(t, cs, "list_messages", map[string]any{"limit": -1})
	wantError(t, cs, "list_messages", map[string]any{"page": -1})
	wantError(t, cs, "list_messages", map[string]any{"provider": "x"})
	wantError(t, cs, "download_attachments", map[string]any{"id": "x", "path": "/tmp"})
}

// jsonType is the type of a schema property; a slice may be written as
// ["null", "array"].
func jsonType(v any) string {
	if list, ok := v.([]any); ok {
		for _, x := range list {
			if x != "null" {
				return fmt.Sprint(x)
			}
		}
	}
	s, _ := v.(string)
	return s
}

// isMapped reports whether argv starts with the words of a command of the map.
func isMapped(argv []string) bool {
	for _, words := range protoncmd.Paths() {
		if len(argv) > len(words) && slices.Equal(argv[:len(words)], words) {
			return true
		}
	}
	return false
}
