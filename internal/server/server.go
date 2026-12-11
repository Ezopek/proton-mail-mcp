// Package server is the stdio MCP server: five read-only mail tools, seven
// that change the mailbox or send mail, four for drafts and eight for filters, each of which runs the pinned proton
// executable with an argument list built by internal/protoncmd and judges the
// run with internal/protonerr.
//
// No tool takes a command, so the model never chooses what runs, and none
// chooses where a file is written. The one path a tool takes is a local file to
// attach to a message that is sent or saved as a draft. Every failure of a run is a tool error
// (isError), never an empty result.
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/protonerr"
)

// Version is the version the server reports to the client. The release build
// sets it from the tag with -ldflags "-X <this package>.Version=X.Y.Z".
var Version = "0.0.0-dev"

// Config says what the server runs and where it writes.
type Config struct {
	// Exe is the path of the proton executable; the caller has verified it.
	Exe string
	// Profile is passed to every run as --profile=; empty leaves the choice to
	// the backend.
	Profile string
	// DownloadDir is the one directory attachments are written to: absolute and
	// free of symlinks (see ResolveDir). It is created at the first download.
	DownloadDir string
	// Env is the environment of every run of the executable (KEY=VALUE entries);
	// nil is the environment of this process.
	Env []string
	// StateDir is the state directory the runs use; it is named in the advice to
	// sign in. Empty leaves the advice without it.
	StateDir string
}

type backend struct {
	cfg Config
	cmd protoncmd.Builder
}

// New returns a server with the stage-1 tools, the stage-2 tools (see changes.go), the stage-3 tools and update_draft of stage 6 (see drafts.go) and the stage-5 tools for filters (see filters.go).
func New(cfg Config) *mcp.Server {
	b := &backend{cfg: cfg, cmd: protoncmd.Builder{Profile: cfg.Profile}}
	s := mcp.NewServer(&mcp.Implementation{Name: "proton-mail-mcp", Version: Version}, nil)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_messages",
		Description: "List or search messages, newest first. Every filter is optional; with none it lists the inbox. A page holds the backend's default number of messages unless limit is given; has_more says whether another page exists.",
		Annotations: readOnly(),
	}, b.listMessages)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_message",
		Description: "Read one message by the id that list_messages shows. The body is plain text unless render is html, in which case it is the original HTML. Reading never changes the mailbox or a calendar.",
		Annotations: readOnly(),
	}, b.getMessage)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_folders_labels",
		Description: "List the account's folders and labels.",
		Annotations: readOnly(),
	}, b.listFoldersLabels)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_addresses",
		Description: "List the account's sender addresses.",
		Annotations: readOnly(),
	}, b.listAddresses)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "download_attachments",
		Description: "Save the attachments of one message into the server's download directory and return the absolute paths of the files written. Without names, every attachment that is not inline is saved; with names, the attachments of those names. An existing file is never overwritten: the new file gets a numbered name.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: ptr(false), IdempotentHint: false, OpenWorldHint: ptr(false)},
	}, b.downloadAttachments)
	b.addChangeTools(s)
	b.addDraftTools(s)
	b.addFilterTools(s)
	return s
}

func readOnly() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: ptr(false)}
}

func ptr[T any](v T) *T { return &v }

type listInput struct {
	Folder  string `json:"folder,omitempty" jsonschema:"folder name or id, for example inbox, archive, or all for every folder"`
	From    string `json:"from,omitempty" jsonschema:"sender address or part of it"`
	Keyword string `json:"keyword,omitempty" jsonschema:"text to look for in the subject, the sender and the recipients"`
	Unread  bool   `json:"unread,omitempty" jsonschema:"only unread messages"`
	After   string `json:"after,omitempty" jsonschema:"first day to include, YYYY-MM-DD"`
	Before  string `json:"before,omitempty" jsonschema:"last day to include, YYYY-MM-DD"`
	Limit   uint   `json:"limit,omitempty" jsonschema:"messages per page; 0 or absent is the backend's default"`
	Page    uint   `json:"page,omitempty" jsonschema:"page number, from 0"`
}

type getInput struct {
	ID     string `json:"id" jsonschema:"message id"`
	Render string `json:"render,omitempty" jsonschema:"text (the default) or html"`
}

type noInput struct{}

type downloadInput struct {
	ID    string   `json:"id" jsonschema:"message id"`
	Names []string `json:"names,omitempty" jsonschema:"file names of the attachments to save, as get_message shows them; absent saves every attachment that is not inline"`
}

func (b *backend) listMessages(ctx context.Context, _ *mcp.CallToolRequest, in listInput) (*mcp.CallToolResult, any, error) {
	argv, err := b.cmd.List(protoncmd.ListFilter{
		Folder: in.Folder, From: in.From, Keyword: in.Keyword, After: in.After, Before: in.Before,
		Unread: in.Unread, Limit: int(in.Limit), Page: int(in.Page),
	})
	if err != nil {
		return nil, nil, err
	}
	return b.passThrough(ctx, argv)
}

func (b *backend) listAddresses(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, any, error) {
	return b.passThrough(ctx, b.cmd.Addresses())
}

func (b *backend) listFoldersLabels(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, any, error) {
	folders, err := b.json(ctx, b.cmd.Folders())
	if err != nil {
		return nil, nil, err
	}
	labels, err := b.json(ctx, b.cmd.Labels())
	if err != nil {
		return nil, nil, err
	}
	out, err := json.Marshal(map[string]json.RawMessage{"folders": folders, "labels": labels})
	if err != nil {
		return nil, nil, err
	}
	return textResult(out), nil, nil
}

// getMessage reads one message. The JSON of "messages get" holds the body in
// its original MIME type, so for text a second read is made only when that type
// is text/html; the result is then the JSON with the text in place of the body.
func (b *backend) getMessage(ctx context.Context, _ *mcp.CallToolRequest, in getInput) (*mcp.CallToolResult, any, error) {
	if in.Render != "" && in.Render != "text" && in.Render != "html" {
		return nil, nil, fmt.Errorf("render must be \"text\" or \"html\", not %q", in.Render)
	}
	argv, err := b.cmd.Get(in.ID)
	if err != nil {
		return nil, nil, err
	}
	raw, err := b.json(ctx, argv)
	if err != nil {
		return nil, nil, err
	}
	if in.Render == "html" {
		return textResult(raw), nil, nil
	}
	var msg map[string]json.RawMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil, nil, errors.New("proton returned a message that is not a JSON object")
	}
	var mime string
	_ = json.Unmarshal(msg["mime_type"], &mime) // a missing or odd type is read as text/plain
	if kind, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(mime)), ";"); kind != "text/html" {
		return textResult(raw), nil, nil
	}
	argv, err = b.cmd.BodyText(in.ID)
	if err != nil {
		return nil, nil, err
	}
	stdout, stderr, code, err := b.run(ctx, argv)
	if err != nil {
		return nil, nil, err
	}
	text, err := protonerr.Text(code, stdout, stderr)
	if err != nil {
		return nil, nil, b.signIn(err)
	}
	if strings.TrimSpace(text) == "" {
		return nil, nil, errors.New("proton exited 0 but printed no text for the body of an HTML message")
	}
	if msg["body"], err = json.Marshal(text); err != nil {
		return nil, nil, err
	}
	out, err := json.Marshal(msg)
	if err != nil {
		return nil, nil, err
	}
	return textResult(out), nil, nil
}

func (b *backend) passThrough(ctx context.Context, argv []string) (*mcp.CallToolResult, any, error) {
	raw, err := b.json(ctx, argv)
	if err != nil {
		return nil, nil, err
	}
	return textResult(raw), nil, nil
}

func textResult(text []byte) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(text)}}}
}

// json runs argv and returns the first JSON value the run printed.
func (b *backend) json(ctx context.Context, argv []string) (json.RawMessage, error) {
	stdout, stderr, code, err := b.run(ctx, argv)
	if err != nil {
		return nil, err
	}
	raw, err := protonerr.Parse(code, stdout, stderr)
	return raw, b.signIn(err)
}

// signIn adds to a "not signed in" error how to sign in: the login command for
// the profile in use and the state directory the server used. Other errors pass.
func (b *backend) signIn(err error) error {
	var e *protonerr.Error
	if !errors.As(err, &e) || e.Kind != protonerr.Auth {
		return err
	}
	profile := b.cfg.Profile
	if profile == "" {
		profile = "default"
	}
	e.SignIn = fmt.Sprintf("sign in again in a terminal with `proton-mail-mcp login --profile %s`", profile)
	if b.cfg.StateDir != "" {
		e.SignIn = fmt.Sprintf("sign in again in a terminal with `proton-mail-mcp login --profile %s --state-dir %s` (the state directory the server uses)", quote(profile), quote(b.cfg.StateDir))
	}
	return err
}

// run starts the executable with argv: no shell, no standard input.
func (b *backend) run(ctx context.Context, argv []string) (stdout, stderr []byte, code int, err error) {
	return b.runWithStdin(ctx, argv, "")
}

// runWithStdin is run with stdin as the standard input of the executable; an empty
// stdin is no input. A run that ends with a nonzero status is not an error here;
// the caller judges its code. A run that was killed by a signal has code -1, which
// is an unknown code.
func (b *backend) runWithStdin(ctx context.Context, argv []string, stdin string) (stdout, stderr []byte, code int, err error) {
	cmd := exec.CommandContext(ctx, b.cfg.Exe, argv...) // #nosec G204 -- the backend executable is the one the operator configured at start; argv is built by protoncmd and no shell is involved
	cmd.Env = b.cfg.Env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ctx.Err() != nil {
			// Windows reports a killed process as status 1; the caller must see -1.
			return out.Bytes(), errOut.Bytes(), -1, nil
		}
		return out.Bytes(), errOut.Bytes(), ee.ExitCode(), nil
	}
	if err != nil {
		return nil, nil, 0, fmt.Errorf("cannot run proton: %w", err)
	}
	return out.Bytes(), errOut.Bytes(), 0, nil
}

// quote makes s one word for the user's shell: double quotes on Windows (the
// path has backslashes), single quotes elsewhere.
func quote(s string) string {
	if runtime.GOOS == "windows" {
		return `"` + s + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
