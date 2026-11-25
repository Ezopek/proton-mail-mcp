package server

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/protonerr"
)

// addDraftTools registers the three tools for drafts: save a new one, save a
// reply to a message, and send one. There is no tool that lists, edits or deletes
// a draft; a draft the server saves stays until it is sent, or deleted in a mail
// app.
func (b *backend) addDraftTools(s *mcp.Server) {
	save := func() *mcp.ToolAnnotations {
		return &mcp.ToolAnnotations{DestructiveHint: ptr(false), OpenWorldHint: ptr(false)}
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "save_draft",
		Description: "Save a new message as a draft in Proton. Nothing is sent. The draft can be opened and edited in the Proton apps, and sent from there or with send_draft. A subject, a body and at least one address in to, cc or bcc are needed. Attachments are paths of local files on the machine the server runs on, any file the server's user can read. Returns the id of the saved draft, which is the full id send_draft takes. A draft stays in Drafts until it is sent or deleted in a mail app; no tool here deletes one.",
		Annotations: save(),
	}, b.saveDraft)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "save_reply_draft",
		Description: "Save a reply to one message, named by its full id as list_messages or get_message returned it, as a draft in Proton. Nothing is sent. The draft sits in the thread of the message it answers, and can be opened and edited in the Proton apps, and sent from there or with send_draft. The recipients are worked out from the message: its sender, or with all every address that was on it. Attachments are paths of local files on the machine the server runs on. Returns the id of the saved draft, which is the full id send_draft takes. A draft stays in Drafts until it is sent or deleted in a mail app; no tool here deletes one.",
		Annotations: save(),
	}, b.saveReplyDraft)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "send_draft",
		Description: "Send an existing draft, named by its full id as save_draft or save_reply_draft returned it, exactly as it is saved: if it was edited in a Proton app, the edited version goes. It goes out at once when the tool is called: the server does not ask for a confirmation, so check the draft first. Returns the id of the sent message. If the outcome is unknown the error says so: the message may have been sent, so check the Sent folder before trying again.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(false), OpenWorldHint: ptr(true)},
	}, b.sendDraft)
}

type sendDraftInput struct {
	ID string `json:"id" jsonschema:"draft to send: its full id as save_draft or save_reply_draft returned it"`
}

func (b *backend) saveDraft(ctx context.Context, _ *mcp.CallToolRequest, in sendInput) (*mcp.CallToolResult, any, error) {
	cmd, err := b.cmd.DraftCreate(protoncmd.SendSpec{
		From: in.From, To: in.To, CC: in.CC, BCC: in.BCC, Subject: in.Subject, Body: in.Body, Attach: in.Attachments,
	})
	if err != nil {
		return nil, nil, err
	}
	return b.idResult(ctx, cmd, protonerr.ParseDraftCreated)
}

func (b *backend) saveReplyDraft(ctx context.Context, _ *mcp.CallToolRequest, in replyInput) (*mcp.CallToolResult, any, error) {
	cmd, err := b.cmd.ReplyDraft(in.ID, protoncmd.ReplySpec{From: in.From, Body: in.Body, Attach: in.Attachments, Everyone: in.All})
	if err != nil {
		return nil, nil, err
	}
	return b.idResult(ctx, cmd, protonerr.ParseDraftSaved)
}

func (b *backend) sendDraft(ctx context.Context, _ *mcp.CallToolRequest, in sendDraftInput) (*mcp.CallToolResult, any, error) {
	argv, err := b.cmd.DraftSend(in.ID)
	if err != nil {
		return nil, nil, err
	}
	return b.idResult(ctx, protoncmd.Command{Argv: argv}, func(code int, stdout, stderr []byte) (protonerr.Result, error) {
		return protonerr.ParseSendDraft(code, stdout, stderr, in.ID)
	})
}
