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

// replyRecipientsHelp is what the tools that make a reply say about who it goes
// to and from where; the recipients are the backend's to work out, and the
// Reply-To of a message is not shown by get_message.
const replyRecipientsHelp = "The reply goes to the Reply-To address of the message when it has one, otherwise to its sender (the Reply-To is set by whoever wrote the message, and get_message does not show it); a reply to a message from Sent goes to the message's original recipients; with all, to everyone who was on the message except the addresses of this account. It leaves from the address the message arrived on, never from a plus alias taken from a header; to reply from a plus alias, give from."

// idsHelp is the description of every parameter that names messages.
const idsHelp = "full message ids exactly as list_messages or get_message returned them; a subject, a sender or a shortened id is refused"

// addChangeTools registers the tools that change the mailbox or send mail.
// There is no tool that deletes, empties or changes a setting, and none of the
// five that change messages takes anything but ids. The tools for drafts are in
// drafts.go.
func (b *backend) addChangeTools(s *mcp.Server) {
	// add_label only adds, so it says it is not destructive; the four others take
	// a message out of its folder, change a label or a flag, which MCP counts as
	// destructive (a hint, not a gate: nothing in the server depends on it).
	additive := func() *mcp.ToolAnnotations {
		return &mcp.ToolAnnotations{DestructiveHint: ptr(false), IdempotentHint: true, OpenWorldHint: ptr(false)}
	}
	change := func() *mcp.ToolAnnotations {
		return &mcp.ToolAnnotations{DestructiveHint: ptr(true), IdempotentHint: true, OpenWorldHint: ptr(false)}
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "move_messages",
		Description: "Move messages, named by id, into a folder: inbox, archive, spam, trash, or one of the account's own folders, by name or id as list_folders_labels shows it (an own folder wins over a system name). Any other name, for example Updates, Social or Starred, and a name that no folder has, is refused. Reports which ids were moved; if fewer than asked were, the result says so.",
		Annotations: change(),
	}, b.moveMessages)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "add_label",
		Description: "Attach a label to messages, named by id. Reports which ids were labelled; if fewer than asked were, the result says so. The label must be one of the account's own, by name or id as list_folders_labels shows it; a name that no label has, and a built-in one such as Starred, is refused.",
		Annotations: additive(),
	}, b.addLabel)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "remove_label",
		Description: "Detach a label from messages, named by id. The label must be one of the account's own, by name or id as list_folders_labels shows it; a name that no label has, and a built-in one such as Starred, is refused. Reports which ids were changed; if fewer than asked were, the result says so.",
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
		Description: "Send a new message. It goes out at once when the tool is called: the server does not ask for a confirmation, so check the recipients, the subject and the body first. At least one address in to, cc or bcc is needed. Attachments are paths of local files on the machine the server runs on, any file the server's user can read. The server saves the message as a draft, reads the draft back and sends that draft. Returns the id of the sent message (the draft's own id) and the from, to, cc and bcc of the draft that was sent. If the outcome is unknown the error says so and names the draft: the message may have been sent, so check Sent and Drafts; if the draft is still in Drafts it was not sent, and the retry is send_draft with that id; if it is in Sent, do not send it again.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(false), OpenWorldHint: ptr(true)},
	}, b.sendMessage)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "reply_to_message",
		Description: "Reply to one message, named by its full id as list_messages or get_message returned it, in the same thread. " + replyRecipientsHelp + " It goes out at once when the tool is called, with no confirmation, so check the body first; with an attachment, call save_reply_draft first and show the recipients it returns. Attachments are paths of local files on the machine the server runs on. The server saves the reply as a draft, reads the draft back and sends that draft. Returns the id of the sent reply (the draft's own id) and the from, to, cc and bcc of the draft that was sent. If the outcome is unknown the error says so and names the draft: the reply may have been sent, so check Sent and Drafts; if the draft is still in Drafts it was not sent, and the retry is send_draft with that id; if it is in Sent, do not send it again.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(false), OpenWorldHint: ptr(true)},
	}, b.replyToMessage)
}

type moveInput struct {
	IDs  []string `json:"ids" jsonschema:"messages to move: full message ids exactly as list_messages or get_message returned them"`
	Into string   `json:"into" jsonschema:"folder to move into: inbox, archive, spam, trash or the name or id of one of the account's own folders"`
}

type labelInput struct {
	IDs   []string `json:"ids" jsonschema:"messages: full message ids exactly as list_messages or get_message returned them"`
	Label string   `json:"label" jsonschema:"name or id of one of the account's own labels, as list_folders_labels shows it"`
}

type markInput struct {
	IDs   []string `json:"ids" jsonschema:"messages: full message ids exactly as list_messages or get_message returned them"`
	State string   `json:"state" jsonschema:"read or unread"`
}

type trashInput struct {
	IDs []string `json:"ids" jsonschema:"messages to trash: full message ids exactly as list_messages or get_message returned them"`
}

type sendInput struct {
	From        string   `json:"from,omitempty" jsonschema:"sender address of the account: any address list_addresses shows, including a connected external address such as Gmail, or a name+tag@domain form of one of them; absent is the primary address"`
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
	From        string   `json:"from,omitempty" jsonschema:"sender address of the account, as list_addresses shows it; absent is the address the message arrived on (the server passes its address_id); a plus alias such as name+tag@example.com is used only when given here"`
	All         bool     `json:"all,omitempty" jsonschema:"reply to everyone who was on the message, not only to its sender"`
	Attachments []string `json:"attachments,omitempty" jsonschema:"paths of local files to attach"`
}

// systemFolders are the only built-in places a message can be moved to by name.
var systemFolders = []string{"inbox", "archive", "spam", "trash"}

// ownID finds the id of the account's own folder or label that name stands for:
// its id, or its name or path without regard to case. It reads the same list
// list_folders_labels returns, key being "folders" or "labels". It returns "" when
// the account has none by that name; two with that name are an error, because
// there is no telling which is meant.
func (b *backend) ownID(ctx context.Context, key string, list []string, name string) (string, error) {
	id, _, err := b.ownItem(ctx, key, list, name)
	return id, err
}

// ownItem is ownID that also returns the name of the item it found, which is what
// a filter is given.
func (b *backend) ownItem(ctx context.Context, key string, list []string, name string) (id, itemName string, err error) {
	raw, err := b.json(ctx, list)
	if err != nil {
		return "", "", err
	}
	var l map[string]json.RawMessage
	var items []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Path string `json:"path"`
	}
	if err := json.Unmarshal(raw, &l); err != nil || json.Unmarshal(l[key], &items) != nil || items == nil {
		return "", "", fmt.Errorf("proton's list of %s is not an object with a %q array", key, key)
	}
	var found []string
	names := map[string]string{}
	for _, x := range items {
		if x.ID == "" {
			continue
		}
		if x.ID == name {
			return x.ID, x.Name, nil
		}
		if (strings.EqualFold(x.Name, name) || strings.EqualFold(x.Path, name)) && !slices.Contains(found, x.ID) {
			found = append(found, x.ID)
			names[x.ID] = x.Name
		}
	}
	if len(found) > 1 {
		return "", "", fmt.Errorf("%q is the name of more than one of the account's %s (ids %s); give the id that list_folders_labels shows", name, key, strings.Join(found, ", "))
	}
	if len(found) == 0 {
		return "", "", nil
	}
	return found[0], names[found[0]], nil
}

// labelID is the id of the account's own label that name stands for. A label that
// is not the account's own, such as a built-in one (Starred), is refused. What the
// builders refuse (an empty name, bad ids) is refused before any list is read.
func (b *backend) labelID(ctx context.Context, name string, ids []string) (string, error) {
	if name == "" {
		return "", protoncmd.ErrEmpty
	}
	if err := protoncmd.CheckIDs(ids); err != nil {
		return "", err
	}
	id, err := b.ownID(ctx, "labels", b.cmd.Labels(), name)
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", fmt.Errorf("the account has no label %q of its own; built-in names such as Starred are refused (list_folders_labels shows the labels)", name)
	}
	return id, nil
}

func (b *backend) moveMessages(ctx context.Context, _ *mcp.CallToolRequest, in moveInput) (*mcp.CallToolResult, any, error) {
	if in.Into == "" {
		return nil, nil, protoncmd.ErrEmpty
	}
	if err := protoncmd.CheckIDs(in.IDs); err != nil {
		return nil, nil, err
	}
	into, err := b.ownID(ctx, "folders", b.cmd.Folders(), in.Into)
	if err != nil {
		return nil, nil, err
	}
	if into == "" {
		if into = strings.ToLower(in.Into); !slices.Contains(systemFolders, into) {
			return nil, nil, fmt.Errorf("the account has no folder %q of its own, and only inbox, archive, spam and trash are accepted as built-in names; Updates, Social, Starred and the like are refused (list_folders_labels shows the folders)", in.Into)
		}
	}
	argv, err := b.cmd.Move(into, in.IDs...)
	if err != nil {
		return nil, nil, err
	}
	return b.change(ctx, argv, "moved", in.IDs)
}

func (b *backend) addLabel(ctx context.Context, _ *mcp.CallToolRequest, in labelInput) (*mcp.CallToolResult, any, error) {
	label, err := b.labelID(ctx, in.Label, in.IDs)
	if err != nil {
		return nil, nil, err
	}
	argv, err := b.cmd.Label(label, in.IDs...)
	if err != nil {
		return nil, nil, err
	}
	return b.change(ctx, argv, "labelled", in.IDs)
}

func (b *backend) removeLabel(ctx context.Context, _ *mcp.CallToolRequest, in labelInput) (*mcp.CallToolResult, any, error) {
	label, err := b.labelID(ctx, in.Label, in.IDs)
	if err != nil {
		return nil, nil, err
	}
	argv, err := b.cmd.Unlabel(label, in.IDs...)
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

// idResult runs cmd, has parse judge the run, and returns the action and the one
// id the backend reported.
func (b *backend) idResult(ctx context.Context, cmd protoncmd.Command, parse func(code int, stdout, stderr []byte) (protonerr.Result, error)) (*mcp.CallToolResult, any, error) {
	r, err := b.runParsed(ctx, cmd, parse)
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

// runParsed runs cmd and has parse judge the run.
func (b *backend) runParsed(ctx context.Context, cmd protoncmd.Command, parse func(code int, stdout, stderr []byte) (protonerr.Result, error)) (protonerr.Result, error) {
	stdout, stderr, code, err := b.runWithStdin(ctx, cmd.Argv, cmd.Stdin)
	if err != nil {
		return protonerr.Result{}, err
	}
	r, err := parse(code, stdout, stderr)
	return r, b.signIn(err)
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
// an error, because the messages it did reach have changed. It is an error when
// the backend names an id nobody asked for, and when it reports a count of 0.
func (b *backend) change(ctx context.Context, argv []string, action string, asked []string) (*mcp.CallToolResult, any, error) {
	return b.changeOf(ctx, argv, action, asked, "messages")
}

// changeOf is change for things that are not messages: noun is what the errors and
// warnings call them.
func (b *backend) changeOf(ctx context.Context, argv []string, action string, asked []string, noun string) (*mcp.CallToolResult, any, error) {
	stdout, stderr, code, err := b.run(ctx, argv)
	if err != nil {
		return nil, nil, err
	}
	r, err := protonerr.ParseResult(code, stdout, stderr, action)
	if err != nil {
		return nil, nil, b.signIn(err)
	}
	res, extra := summarise(action, asked, r, noun)
	if len(extra) > 0 {
		return nil, nil, fmt.Errorf("the backend reported a change to other %s: %s (of the %d asked for, it reported %d as %s); read the %s to see what changed", noun, strings.Join(extra, ", "), res.Requested, len(res.ChangedIDs), action, noun)
	}
	if len(res.ChangedIDs) == 0 && r.Count == 0 {
		return nil, nil, fmt.Errorf("proton exited 0 but reported no change to any of the %d %s asked for (%s, count 0); nothing was changed", res.Requested, noun, action)
	}
	out, err := json.Marshal(res)
	if err != nil {
		return nil, nil, err
	}
	return textResult(out), nil, nil
}

// summarise compares what was asked for with what the backend printed. Only ids
// that were asked for count as changed; an id the backend reports and nobody
// asked for is returned as extra.
func summarise(action string, asked []string, r protonerr.Result, noun string) (res changeResult, extra []string) {
	var want []string
	for _, id := range asked {
		if !slices.Contains(want, id) {
			want = append(want, id)
		}
	}
	res = changeResult{Action: action, Requested: len(want), Changed: r.Count, ChangedIDs: []string{}}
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
		problems = append(problems, fmt.Sprintf("the backend reported %d changed but did not say which ids, so none is confirmed; read the %s to check", r.Count, noun))
	} else {
		for _, id := range want {
			if !slices.Contains(res.ChangedIDs, id) {
				res.NotChangedIDs = append(res.NotChangedIDs, id)
			}
		}
		if len(res.NotChangedIDs) > 0 {
			problems = append(problems, fmt.Sprintf("only %d of %d %s were changed; the others were left as they were", len(res.ChangedIDs), res.Requested, noun))
		}
	}
	if r.Count != res.Requested {
		problems = append(problems, fmt.Sprintf("the backend counted %d changed, %d were asked for", r.Count, res.Requested))
	}
	res.Complete = len(problems) == 0
	res.Warning = strings.Join(problems, "; ")
	return res, extra
}
