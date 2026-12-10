//go:build live

// Package live is the live acceptance run of the server against two dedicated test
// accounts. It is not part of the gate: the build tag keeps it out of every
// ordinary build, vet and test. docs/live-acceptance.md says who runs it and how.
//
//	go test -tags live -count=1 -timeout 20m -v ./test/live
package live

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ezopek/proton-mail-mcp/internal/backendenv"
)

const (
	envA      = "PMM_ACCEPT_PROFILE_A"
	envB      = "PMM_ACCEPT_PROFILE_B"
	envLabel  = "PMM_ACCEPT_LABEL"
	envFolder = "PMM_ACCEPT_FOLDER"
)

// account is one test account: its backend profile, the server running against it
// and its own address.
type account struct {
	name    string // "A" or "B", for messages
	profile string
	sess    *mcp.ClientSession
	addr    string
}

// harness holds what the run created, so that the cleanup can remove it.
type harness struct {
	t       *testing.T
	backend string   // the backend executable, for the cleanup, which does not go through the server
	env     []string // its environment: the same private one the server gives it
	token   string   // in the subject of everything the run makes
	accts   []*account
	drafts  map[*account][]string // drafts made and not yet known to be sent
}

func TestAcceptance(t *testing.T) {
	profA, profB := os.Getenv(envA), os.Getenv(envB)
	if profA == "" || profB == "" || profA == profB {
		t.Fatalf("set %s and %s to the profiles of two different, already signed-in test accounts (sign in with proton-mail-mcp login --profile NAME); nothing was run", envA, envB)
	}
	h := &harness{t: t, token: fmt.Sprintf("pmm-accept-%d", time.Now().Unix()), drafts: map[*account][]string{}}
	a, b := &account{name: "A", profile: profA}, &account{name: "B", profile: profB}
	h.accts = []*account{a, b}

	// The server binary lives in a directory of its own, not in t.TempDir(): on Windows an
	// executable cannot be deleted while a process runs from it or a scanner holds it, and
	// the testing package would fail the whole run on that. The directory is removed here,
	// with retries, after the servers have been closed, and a failure is only logged.
	binDir, err := os.MkdirTemp("", "pmm-accept-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for i := 0; ; i++ {
			if err := os.RemoveAll(binDir); err == nil {
				return
			} else if i == 20 {
				t.Logf("could not remove %s: %v", binDir, err)
				return
			}
			time.Sleep(500 * time.Millisecond)
		}
	})
	server := h.build(binDir)
	state, err := backendenv.StateDir(runtime.GOOS, os.Getenv, "")
	if err != nil {
		t.Fatal(err)
	}
	h.env = backendenv.Env(runtime.GOOS, os.Environ(), backendenv.Home(runtime.GOOS, state))

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	for _, ac := range h.accts {
		ac.sess = h.connect(ctx, server, ac.profile)
		sess := ac.sess
		t.Cleanup(func() { _ = sess.Close() }) // runs before the removal of binDir
	}

	// Registered before the first change, so that it runs after a failed step too.
	// It is registered after the sessions, so it runs before they are closed.
	var filtersBefore, listsBefore [2]string
	for i, ac := range h.accts {
		filtersBefore[i] = h.ids(h.backendJSON(ac, "mail", "settings", "filters", "list"), "filters")
		listsBefore[i] = h.ids(h.backendJSON(ac, "mail", "settings", "folders", "list"), "folders") + "|" + h.ids(h.backendJSON(ac, "mail", "settings", "labels", "list"), "labels")
	}
	t.Cleanup(func() {
		h.cleanup(filtersBefore, listsBefore)
	})

	// A failed step ends the run; the cleanup still restores the accounts.
	if !h.stepRead(ctx, a, b) {
		return
	}
	label, folder := h.labelAndFolder(ctx, b)
	_ = h.stepSendAndReply(ctx, a, b) && h.stepDrafts(ctx, a, b) && h.stepOrganise(ctx, b, label, folder) && h.stepFilters(ctx, b, folder)
}

// step runs fn as a subtest; the helpers report through h.t, which is the subtest's while it runs.
func (h *harness) step(name string, fn func(t *testing.T)) bool {
	parent := h.t
	return parent.Run(name, func(t *testing.T) {
		h.t = t
		defer func() { h.t = parent }()
		fn(t)
	})
}

// build builds the server into dir and installs the pinned backend next to it, where the
// server looks for it. It returns the path of the server.
func (h *harness) build(dir string) string {
	t := h.t
	exe := "proton-mail-mcp"
	be := "proton"
	if runtime.GOOS == "windows" {
		exe += ".exe"
		be += ".exe"
	}
	server := filepath.Join(dir, exe)
	out, err := exec.Command("go", "build", "-mod=readonly", "-o", server, "../../cmd/proton-mail-mcp").CombinedOutput() // #nosec G204 -- go build of this repository into a path this test made
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	src := filepath.Join("..", "..", "backend", be)
	if err := os.MkdirAll(filepath.Join(dir, "backend"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.backend = filepath.Join(dir, "backend", be)
	in, err := os.Open(src)
	if err != nil {
		t.Fatalf("the pinned backend is missing (run: go run ./tools/backendfetch --target .): %v", err)
	}
	defer in.Close()
	dst, err := os.OpenFile(h.backend, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, in); err != nil {
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
	return server
}

func (h *harness) connect(ctx context.Context, server, profile string) *mcp.ClientSession {
	dl := filepath.Join(filepath.Dir(server), "downloads-"+profile)
	cmd := exec.Command(server, "--profile", profile, "--download-dir", dl) // #nosec G204 -- the server this test built
	sess, err := mcp.NewClient(&mcp.Implementation{Name: "live-acceptance", Version: "0"}, nil).Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		h.t.Fatalf("cannot start the server for profile %q: %v", profile, err)
	}
	return sess
}

// call runs one tool and returns its JSON result; a tool error fails the step.
func (h *harness) call(ctx context.Context, ac *account, tool string, args map[string]any) map[string]any {
	h.t.Helper()
	res, err := ac.sess.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		h.t.Fatalf("%s on %s: %v", tool, ac.name, err)
	}
	var text string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text += tc.Text
		}
	}
	if res.IsError {
		h.t.Fatalf("%s on %s failed: %s", tool, ac.name, text)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		h.t.Fatalf("%s on %s: the result is not JSON: %v", tool, ac.name, err)
	}
	if c, ok := m["complete"].(bool); ok && !c { // a change that reached only some of what it named
		h.t.Fatalf("%s on %s did not complete: %s", tool, ac.name, text)
	}
	return m
}

// idsOf returns the ids a change tool reports.
func idsOf(m map[string]any) []string {
	if id, ok := m["id"].(string); ok { // save_draft, create_filter and update_filter report one id
		return []string{id}
	}
	var out []string
	if l, ok := m["ids"].([]any); ok {
		for _, v := range l {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// find polls until a message whose subject contains want shows up in the account's
// folder, because Proton's search lags a few seconds. It returns the id.
func (h *harness) find(ctx context.Context, ac *account, folder, want string) string {
	h.t.Helper()
	for i := 0; i < 30; i++ {
		m := h.call(ctx, ac, "list_messages", map[string]any{"folder": folder, "keyword": h.token, "limit": 50})
		if l, ok := m["messages"].([]any); ok {
			for _, v := range l {
				if mm, ok := v.(map[string]any); ok {
					if s, _ := mm["subject"].(string); strings.Contains(s, want) {
						return mm["id"].(string)
					}
				}
			}
		}
		time.Sleep(4 * time.Second)
	}
	h.t.Fatalf("no message %q in %q of account %s after 2 minutes", want, folder, ac.name)
	return ""
}

func (h *harness) stepRead(ctx context.Context, a, b *account) bool {
	return h.step("read", func(t *testing.T) {
		for _, ac := range h.accts {
			h.call(ctx, ac, "list_messages", map[string]any{"limit": 5})
			h.call(ctx, ac, "list_folders_labels", nil)
			addrs, _ := h.call(ctx, ac, "list_addresses", nil)["addresses"].([]any)
			if len(addrs) == 0 {
				t.Fatalf("account %s lists no address", ac.name)
			}
			ac.addr, _ = addrs[0].(map[string]any)["email"].(string)
			if ac.addr == "" {
				t.Fatalf("account %s: the first address has no email", ac.name)
			}
		}
		if a.addr == b.addr {
			t.Fatal("the two profiles are the same account")
		}
	})
}

func (h *harness) stepSendAndReply(ctx context.Context, a, b *account) bool {
	return h.step("send and reply", func(t *testing.T) {
		h.call(ctx, a, "send_message", map[string]any{"to": []string{b.addr}, "subject": h.token + " send", "body": "live acceptance, " + h.token})
		id := h.find(ctx, b, "inbox", h.token+" send")
		msg := h.call(ctx, b, "get_message", map[string]any{"id": id})
		if body, _ := msg["body"].(string); !strings.Contains(body, "live acceptance, "+h.token) {
			t.Fatal("the message B received does not hold the body A sent")
		}
		h.call(ctx, b, "reply_to_message", map[string]any{"id": id, "body": "reply, " + h.token})
		h.find(ctx, a, "inbox", h.token+" send") // the reply keeps the subject, with "Re: " in front
	})
}

func (h *harness) stepDrafts(ctx context.Context, a, b *account) bool {
	return h.step("drafts", func(t *testing.T) {
		d := idsOf(h.call(ctx, a, "save_draft", map[string]any{"to": []string{b.addr}, "subject": h.token + " draft", "body": "first text"}))
		if len(d) != 1 {
			t.Fatalf("save_draft returned %d ids", len(d))
		}
		h.drafts[a] = append(h.drafts[a], d[0])
		h.call(ctx, a, "update_draft", map[string]any{"id": d[0], "body": "second text, " + h.token})
		h.call(ctx, a, "send_draft", map[string]any{"id": d[0]})
		h.find(ctx, b, "inbox", h.token+" draft")
	})
}

// labelAndFolder picks the label and the folder of account B the run uses: the ones named
// in the environment, else the first of each. The run cannot make them.
func (h *harness) labelAndFolder(ctx context.Context, b *account) (label, folder string) {
	m := h.call(ctx, b, "list_folders_labels", nil)
	pick := func(key, env string) string {
		if v := os.Getenv(env); v != "" {
			return v
		}
		inner, _ := m[key].(map[string]any) // list_folders_labels nests each list under its own key
		if l, ok := inner[key].([]any); ok && len(l) > 0 {
			n, _ := l[0].(map[string]any)["name"].(string)
			return n
		}
		h.t.Fatalf("test account B has no %s; make one in the mail app, or name one with %s", key, env)
		return ""
	}
	return pick("labels", envLabel), pick("folders", envFolder)
}

func (h *harness) stepOrganise(ctx context.Context, b *account, label, folder string) bool {
	return h.step("labels and folders", func(t *testing.T) {
		id := h.find(ctx, b, "inbox", h.token+" send")
		ids := []string{id}
		h.call(ctx, b, "add_label", map[string]any{"ids": ids, "label": label})
		h.call(ctx, b, "remove_label", map[string]any{"ids": ids, "label": label})
		// A new message is unread, and a mark_messages call that changes nothing is an error:
		// mark it read first, then unread, so each call changes the state.
		h.call(ctx, b, "mark_messages", map[string]any{"ids": ids, "state": "read"})
		h.call(ctx, b, "mark_messages", map[string]any{"ids": ids, "state": "unread"})
		h.call(ctx, b, "move_messages", map[string]any{"ids": ids, "into": folder})
		h.call(ctx, b, "move_messages", map[string]any{"ids": ids, "into": "inbox"})
		h.call(ctx, b, "trash_messages", map[string]any{"ids": ids})
	})
}

func (h *harness) stepFilters(ctx context.Context, b *account, folder string) bool {
	return h.step("filters", func(t *testing.T) {
		rule := func(name string) map[string]any {
			return map[string]any{
				"name":       name,
				"conditions": []map[string]any{{"field": "subject", "comparator": "contains", "value": h.token + " never"}},
				"into":       folder,
			}
		}
		fid := idsOf(h.call(ctx, b, "create_filter", rule(h.token+" filter")))
		if len(fid) != 1 {
			t.Fatalf("create_filter returned %d ids", len(fid))
		}
		h.call(ctx, b, "get_filter", map[string]any{"id": fid[0]})
		h.call(ctx, b, "disable_filters", map[string]any{"ids": fid})
		h.call(ctx, b, "enable_filters", map[string]any{"ids": fid})
		upd := rule(h.token + " filter, changed")
		upd["id"] = fid[0]
		h.call(ctx, b, "update_filter", upd)
		list := h.call(ctx, b, "list_filters", nil)
		if !strings.Contains(fmt.Sprint(list), h.token+" filter, changed") {
			t.Fatal("list_filters does not show the changed filter")
		}
		// Reordering the only filter is no change, which the backend rejects: make a second.
		second := idsOf(h.call(ctx, b, "create_filter", rule(h.token+" filter 2")))
		if len(second) != 1 {
			t.Fatalf("create_filter returned %d ids", len(second))
		}
		h.call(ctx, b, "reorder_filters", map[string]any{"ids": []string{second[0], fid[0]}})
	})
}

// backendJSON runs the pinned backend directly, with the profile of ac, and returns its
// JSON output. Only the cleanup and the before/after check use it, never a step.
func (h *harness) backendJSON(ac *account, args ...string) map[string]any {
	m, err := h.backendRead(ac, args...)
	if err != nil {
		h.t.Fatalf("backend %s on %s: %v", strings.Join(args, " "), ac.name, err)
	}
	return m
}

func (h *harness) backendRead(ac *account, args ...string) (map[string]any, error) {
	out, err := h.backendRun(ac, args...)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		return nil, fmt.Errorf("not JSON: %w", err)
	}
	return m, nil
}

func (h *harness) backendRun(ac *account, args ...string) ([]byte, error) {
	argv := append([]string{"--profile=" + ac.profile, "--output=json", "--quiet=true", "--no-input=true", "--no-log=true", "--yes=true"}, args...)
	cmd := exec.Command(h.backend, argv...) // #nosec G204 -- the pinned backend and arguments written in this file
	cmd.Env = h.env
	return cmd.Output()
}

// ids joins the ids under key into one comparable string.
func (h *harness) ids(m map[string]any, key string) string {
	var ids []string
	if l, ok := m[key].([]any); ok {
		for _, v := range l {
			if mm, ok := v.(map[string]any); ok {
				ids = append(ids, fmt.Sprint(mm["id"]))
			}
		}
	}
	return strings.Join(sortStrings(ids), ",")
}

func sortStrings(s []string) []string {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s
}

// cleanup restores both accounts. It does not stop at the first failure: it removes every
// draft, filter and message that carries the run's token, permanently, then checks that
// the account's filters, folders and labels are as before. The backend is used directly
// because the server has no delete, by design. The token is in the subject of everything
// the run made, so nothing of the account's own is touched.
func (h *harness) cleanup(filtersBefore, listsBefore [2]string) {
	t := h.t
	for i, ac := range h.accts {
		for _, d := range h.drafts[ac] { // a draft that was never sent; an error here is expected for a sent one
			_, _ = h.backendRun(ac, "mail", "drafts", "delete", "--", d)
		}
		fm, err := h.backendRead(ac, "mail", "settings", "filters", "list")
		if err != nil {
			t.Errorf("account %s: filters could not be listed: %v", ac.name, err)
		}
		if fl, ok := fm["filters"].([]any); ok {
			for _, v := range fl {
				if m, ok := v.(map[string]any); ok && strings.Contains(fmt.Sprint(m["name"]), h.token) {
					if _, err := h.backendRun(ac, "mail", "settings", "filters", "delete", "--", fmt.Sprint(m["id"])); err != nil {
						t.Errorf("account %s: filter %v could not be deleted: %v", ac.name, m["name"], err)
					}
				}
			}
		}
		// The search lags, so look again until a pass finds nothing.
		// The search lags: it is empty only when three passes in a row, 4 s apart, find nothing.
		empty := 0
		for pass := 0; ; pass++ {
			var left []string
			failed := false
			// "all" leaves out Trash and Spam while Proton's almost-all-mail setting is on, so name them.
			seen := map[string]bool{}
			for _, folder := range []string{"all", "drafts", "trash", "spam"} {
				m, err := h.backendRead(ac, "mail", "messages", "list", "--folder="+folder, "--keyword="+h.token, "--limit=100")
				if err != nil {
					t.Errorf("account %s: messages could not be listed: %v", ac.name, err)
					failed = true
					break
				}
				if l, ok := m["messages"].([]any); ok {
					for _, v := range l {
						if id := fmt.Sprint(v.(map[string]any)["id"]); !seen[id] {
							seen[id] = true
							left = append(left, id)
						}
					}
				}
			}
			if failed {
				break
			}
			if len(left) == 0 {
				if empty++; empty == 3 {
					break
				}
				time.Sleep(4 * time.Second)
				continue
			}
			empty = 0
			if pass == 20 {
				t.Errorf("account %s: %d messages with the token %q are left; delete them in the mail app", ac.name, len(left), h.token)
				break
			}
			if _, err := h.backendRun(ac, append([]string{"mail", "messages", "delete", "--"}, left...)...); err != nil {
				t.Errorf("account %s: delete: %v", ac.name, err)
			}
			time.Sleep(4 * time.Second)
		}
		if fm, err := h.backendRead(ac, "mail", "settings", "filters", "list"); err != nil || h.ids(fm, "filters") != filtersBefore[i] {
			t.Errorf("account %s: the filters are not as before the run (%v)", ac.name, err)
		}
		if lm, err := h.backendRead(ac, "mail", "settings", "folders", "list"); err != nil || h.ids(lm, "folders") != strings.Split(listsBefore[i], "|")[0] {
			t.Errorf("account %s: the folders are not as before the run (%v)", ac.name, err)
		}
		if lm, err := h.backendRead(ac, "mail", "settings", "labels", "list"); err != nil || h.ids(lm, "labels") != strings.Split(listsBefore[i], "|")[1] {
			t.Errorf("account %s: the labels are not as before the run (%v)", ac.name, err)
		}
	}
}
