package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/protonerr"
)

// idsHelp is the description of every parameter that names messages.
const idsHelp = "full message ids exactly as list_messages or get_message returned them; a subject, a sender or a shortened id is refused"

// addChangeTools registers the tools that change the mailbox or send mail.
// There is no tool that deletes, empties or changes a setting, and none of the
// five that change messages takes anything but ids. The tools for drafts are in
// drafts.go.
func (b *backend) addChangeTools(s *mcp.Server) {
	change := func() *mcp.ToolAnnotations {
		return &mcp.ToolAnnotations{DestructiveHint: ptr(false), IdempotentHint: true, OpenWorldHint: ptr(false)}
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "move_messages",
		Description: "Move messages, named by id, into a folder: a system folder (inbox, archive, spam, trash) or one of the account's own, by name. Reports which ids were moved; if fewer than asked were, the result says so.",
		Annotations: change(),
	}, b.moveMessages)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "add_label",
		Description: "Attach a label to messages, named by id. Reports which ids were labelled; if fewer than asked were, the result says so. The label must exist; list_folders_labels shows them.",
		Annotations: change(),
	}, b.addLabel)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "remove_label",
		Description: "Detach a label from messages, named by id. Reports which ids were changed; if fewer than asked were, the result says so.",
		Annotations: change(),
	}, b.removeLabel)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "mark_messages",
		Description: "Mark messages, named by id, as read or as unread. Reports which ids were changed; if fewer than asked were, the result says so.",
		Annotations: change(),
	}, b.markMessages)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "trash_messages",
		Description: "Move messages, named by id, to the trash, where Proton keeps them for a time. There is no tool that deletes a message for good. Reports which ids were trashed; if fewer than asked were, the result says so.",
		Annotations: change(),
	}, b.trashMessages)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "send_message",
		Description: "Send a new message. It goes out at once when the tool is called: the server does not ask for a confirmation, so check the recipients, the subject and the body first. At least one address in to, cc or bcc is needed. Attachments are paths of local files on the machine the server runs on, any file the server's user can read. Returns the id of the sent message. If the outcome is unknown the error says so: the message may have been sent, so check the Sent folder before trying again.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(false), OpenWorldHint: ptr(true)},
	}, b.sendMessage)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "reply_to_message",
		Description: "Reply to one message, named by its full id as list_messages or get_message returned it, in the same thread. The recipients are worked out from the message: its sender, or with all every address that was on it. It goes out at once when the tool is called, with no confirmation, so check the body first. Attachments are paths of local files on the machine the server runs on. Returns the id of the sent reply. If the outcome is unknown the error says so: the reply may have been sent, so check the Sent folder before trying again.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(false), OpenWorldHint: ptr(true)},
	}, b.replyToMessage)
}

type moveInput struct {
	IDs  []string `json:"ids" jsonschema:"messages to move: full message ids exactly as list_messages or get_message returned them"`
	Into string   `json:"into" jsonschema:"folder to move into: inbox, archive, spam, trash or the name of one of the account's own folders"`
}

type labelInput struct {
	IDs   []string `json:"ids" jsonschema:"messages: full message ids exactly as list_messages or get_message returned them"`
	Label string   `json:"label" jsonschema:"label name, as list_folders_labels shows it"`
}

type markInput struct {
	IDs   []string `json:"ids" jsonschema:"messages: full message ids exactly as list_messages or get_message returned them"`
	State string   `json:"state" jsonschema:"read or unread"`
}

type trashInput struct {
	IDs []string `json:"ids" jsonschema:"messages to trash: full message ids exactly as list_messages or get_message returned them"`
}

type sendInput struct {
	From        string   `json:"from,omitempty" jsonschema:"sender address of the account, as list_addresses shows it; absent is the primary address"`
	To          []string `json:"to,omitempty" jsonschema:"recipient addresses"`
	CC          []string `json:"cc,omitempty" jsonschema:"copy recipient addresses"`
	BCC         []string `json:"bcc,omitempty" jsonschema:"blind copy recipient addresses"`
	Subject     string   `json:"subject" jsonschema:"subject line"`
	Body        string   `json:"body" jsonschema:"message text"`
	Attachments []string `json:"attachments,omitempty" jsonschema:"paths of local files to attach"`
}

type replyInput struct {
	ID          string   `json:"id" jsonschema:"message to reply to: its full id as list_messages or get_message returned it"`
	Body        string   `json:"body" jsonschema:"reply text"`
	From        string   `json:"from,omitempty" jsonschema:"sender address of the account; absent is the address the message arrived on"`
	All         bool     `json:"all,omitempty" jsonschema:"reply to everyone who was on the message, not only to its sender"`
	Attachments []string `json:"attachments,omitempty" jsonschema:"paths of local files to attach"`
}

func (b *backend) moveMessages(ctx context.Context, _ *mcp.CallToolRequest, in moveInput) (*mcp.CallToolResult, any, error) {
	argv, err := b.cmd.Move(in.Into, in.IDs...)
	if err != nil {
		return nil, nil, err
	}
	return b.change(ctx, argv, "moved", in.IDs)
}

func (b *backend) addLabel(ctx context.Context, _ *mcp.CallToolRequest, in labelInput) (*mcp.CallToolResult, any, error) {
	argv, err := b.cmd.Label(in.Label, in.IDs...)
	if err != nil {
		return nil, nil, err
	}
	return b.change(ctx, argv, "labelled", in.IDs)
}

func (b *backend) removeLabel(ctx context.Context, _ *mcp.CallToolRequest, in labelInput) (*mcp.CallToolResult, any, error) {
	argv, err := b.cmd.Unlabel(in.Label, in.IDs...)
	if err != nil {
		return nil, nil, err
	}
	return b.change(ctx, argv, "unlabelled", in.IDs)
}

func (b *backend) markMessages(ctx context.Context, _ *mcp.CallToolRequest, in markInput) (*mcp.CallToolResult, any, error) {
	switch in.State {
	case "read":
		argv, err := b.cmd.MarkRead(in.IDs...)
		if err != nil {
			return nil, nil, err
		}
		return b.change(ctx, argv, "marked_read", in.IDs)
	case "unread":
		argv, err := b.cmd.MarkUnread(in.IDs...)
		if err != nil {
			return nil, nil, err
		}
		return b.change(ctx, argv, "marked_unread", in.IDs)
	}
	return nil, nil, fmt.Errorf("state must be \"read\" or \"unread\", not %q", in.State)
}

func (b *backend) trashMessages(ctx context.Context, _ *mcp.CallToolRequest, in trashInput) (*mcp.CallToolResult, any, error) {
	argv, err := b.cmd.Trash(in.IDs...)
	if err != nil {
		return nil, nil, err
	}
	return b.change(ctx, argv, "trashed", in.IDs)
}

func (b *backend) sendMessage(ctx context.Context, _ *mcp.CallToolRequest, in sendInput) (*mcp.CallToolResult, any, error) {
	cmd, err := b.cmd.Send(protoncmd.SendSpec{
		From: in.From, To: in.To, CC: in.CC, BCC: in.BCC, Subject: in.Subject, Body: in.Body, Attach: in.Attachments,
	})
	if err != nil {
		return nil, nil, err
	}
	return b.send(ctx, cmd)
}

func (b *backend) replyToMessage(ctx context.Context, _ *mcp.CallToolRequest, in replyInput) (*mcp.CallToolResult, any, error) {
	cmd, err := b.cmd.Reply(in.ID, protoncmd.ReplySpec{From: in.From, Body: in.Body, Attach: in.Attachments, Everyone: in.All})
	if err != nil {
		return nil, nil, err
	}
	return b.send(ctx, cmd)
}

// send runs a send or a reply and returns the id of the new message. A failure
// that may have come after the request went out is the error of unknown outcome.
func (b *backend) send(ctx context.Context, cmd protoncmd.Command) (*mcp.CallToolResult, any, error) {
	return b.idResult(ctx, cmd, protonerr.ParseSend)
}

// idResult runs cmd, has parse judge the run, and returns the action and the one
// id the backend reported.
func (b *backend) idResult(ctx context.Context, cmd protoncmd.Command, parse func(code int, stdout, stderr []byte) (protonerr.Result, error)) (*mcp.CallToolResult, any, error) {
	stdout, stderr, code, err := b.runWithStdin(ctx, cmd.Argv, cmd.Stdin)
	if err != nil {
		return nil, nil, err
	}
	r, err := parse(code, stdout, stderr)
	if err != nil {
		return nil, nil, err
	}
	out, err := json.Marshal(struct {
		Action string `json:"action"`
		ID     string `json:"id"`
	}{r.Action, r.IDs[0]})
	if err != nil {
		return nil, nil, err
	}
	return textResult(out), nil, nil
}

// changeResult is what a tool that changes messages returns. Changed is the
// backend's own count. Complete is true only when the backend changed exactly the
// messages that were asked for, so a reader never has to compare the lists.
type changeResult struct {
	Action        string   `json:"action"`
	Requested     int      `json:"requested"`
	Changed       int      `json:"changed"`
	ChangedIDs    []string `json:"changed_ids"`
	NotChangedIDs []string `json:"not_changed_ids,omitempty"`
	Complete      bool     `json:"complete"`
	Warning       string   `json:"warning,omitempty"`
}

// change runs a command that changes the messages in asked and reports which of
// them the backend changed. The backend exits 0 when it changed only some of
// them and says which in ids; the others are named only on its standard error.
// A change that reached some is a result with Complete false and a warning, not
// an error, because the messages it did reach have changed; one that confirms
// none of them is an error.
func (b *backend) change(ctx context.Context, argv []string, action string, asked []string) (*mcp.CallToolResult, any, error) {
	stdout, stderr, code, err := b.run(ctx, argv)
	if err != nil {
		return nil, nil, err
	}
	r, err := protonerr.ParseResult(code, stdout, stderr, action)
	if err != nil {
		return nil, nil, err
	}
	res := summarise(action, asked, r)
	if len(res.ChangedIDs) == 0 && (r.Count == 0 || len(r.IDs) > 0) {
		return nil, nil, fmt.Errorf("proton exited 0 but none of the %d messages asked for is reported as changed (%s, count %d); nothing was changed", res.Requested, action, r.Count)
	}
	out, err := json.Marshal(res)
	if err != nil {
		return nil, nil, err
	}
	return textResult(out), nil, nil
}

// summarise compares what was asked for with what the backend printed. Only ids
// that were asked for count as changed; an id the backend reports and nobody
// asked for is named in the warning.
func summarise(action string, asked []string, r protonerr.Result) changeResult {
	var want []string
	for _, id := range asked {
		if !slices.Contains(want, id) {
			want = append(want, id)
		}
	}
	res := changeResult{Action: action, Requested: len(want), Changed: r.Count, ChangedIDs: []string{}}
	var extra []string
	for _, id := range r.IDs {
		switch {
		case slices.Contains(res.ChangedIDs, id) || slices.Contains(extra, id):
		case slices.Contains(want, id):
			res.ChangedIDs = append(res.ChangedIDs, id)
		default:
			extra = append(extra, id)
		}
	}
	var problems []string
	if len(r.IDs) == 0 {
		problems = append(problems, fmt.Sprintf("the backend reported %d changed but did not say which ids, so none is confirmed; read the messages to check", r.Count))
	} else {
		for _, id := range want {
			if !slices.Contains(res.ChangedIDs, id) {
				res.NotChangedIDs = append(res.NotChangedIDs, id)
			}
		}
		if len(res.NotChangedIDs) > 0 {
			problems = append(problems, fmt.Sprintf("only %d of %d messages were changed; the others were left as they were", len(res.ChangedIDs), res.Requested))
		}
	}
	if r.Count != res.Requested {
		problems = append(problems, fmt.Sprintf("the backend counted %d changed, %d were asked for", r.Count, res.Requested))
	}
	if len(extra) > 0 {
		problems = append(problems, "the backend also named ids that were not asked for: "+strings.Join(extra, ", "))
	}
	res.Complete = len(problems) == 0
	res.Warning = strings.Join(problems, "; ")
	return res
}
