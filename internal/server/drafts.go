package server

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/protonerr"
)

// addDraftTools registers the four tools for drafts: save a new one, save a
// reply to a message (in send.go), change one that is saved, and send one. There is
// no tool that lists or deletes a draft; a draft the server saves stays until it is
// sent, or deleted in a mail app.

// noSignatureHelp says what a draft saved without the option has: Proton adds the
// address's signature, and its footer.
const noSignatureHelp = " Without no_signature Proton adds the signature of the sending address to the draft, and Proton's footer if the account has one; with no_signature true it adds neither. The option is for this save only: an update_draft adds no signature."

func (b *backend) addDraftTools(s *mcp.Server) {
	save := func() *mcp.ToolAnnotations {
		return &mcp.ToolAnnotations{DestructiveHint: ptr(false), OpenWorldHint: ptr(false)}
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "save_draft",
		Description: "Save a new message as a draft in Proton. Nothing is sent. The draft can be opened and edited in the Proton apps, and sent from there or with send_draft. A subject, a body and at least one address in to, cc or bcc are needed. Attachments are paths of local files on the machine the server runs on, any file the server's user can read. Returns the id of the saved draft, which is the full id send_draft and update_draft take." + noSignatureHelp + " A draft stays in Drafts until it is sent or deleted in a mail app; no tool here deletes one.",
		Annotations: save(),
	}, b.saveDraft)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "save_reply_draft",
		Description: "Save a reply to one message, named by its full id as list_messages or get_message returned it, as a draft in Proton. Nothing is sent. The draft sits in the thread of the message it answers, and can be opened and edited in the Proton apps, and sent from there or with send_draft. " + replyRecipientsHelp + " Before replying with an attachment, show the recipients this tool returns. Attachments are paths of local files on the machine the server runs on. Returns the id of the saved draft, which is the full id send_draft and update_draft take, and the from, to, cc and bcc of the draft, read back from Proton." + noSignatureHelp + " A draft stays in Drafts until it is sent or deleted in a mail app; no tool here deletes one.",
		Annotations: save(),
	}, b.saveReplyDraft)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_draft",
		Description: "Change a draft that is saved in Proton, named by its full id as save_draft or save_reply_draft returned it. Every field except id is optional, and a field that is not given is not changed; a call that gives none is refused. Recipient lists given (to, cc, bcc) are replaced, not added to, and a list cannot be emptied: an empty list is refused, and so is an empty body, subject or from: leave a field out to keep it. A body given replaces the whole text of the draft, including the quoted original of a reply and any signature: to keep them, read the draft with get_message and send its body back whole. A body given is stored as plain text: for an HTML draft this loses the formatting and any non-text content of the signature, and get_message shows such a draft as text. An update adds no signature. Changing the subject of a reply draft takes it out of the thread of the message it answers; changing its body keeps it in the thread. attachments adds files, paths of local files on the machine the server runs on; remove_attachments removes attachments by file name or id. Nothing is sent: send the draft with send_draft. Returns the id of the draft, which does not change, and its from, to, cc, bcc and subject after the change, read back from Proton. It overwrites what it replaces, and the old text is not kept.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(true), OpenWorldHint: ptr(false)},
	}, b.updateDraft)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "send_draft",
		Description: "Send an existing draft, named by its full id as save_draft or save_reply_draft returned it, exactly as it is stored in Drafts. It goes out at once when the tool is called: the server does not ask for a confirmation, so check the draft first. Returns the id of the sent message. If the outcome is unknown the error says so and names the draft: the message may have been sent, so check Sent and Drafts; if the draft is still in Drafts it was not sent, and the retry is send_draft with that id; if it is in Sent, do not send it again.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(false), OpenWorldHint: ptr(true)},
	}, b.sendDraft)
}

type sendDraftInput struct {
	ID string `json:"id" jsonschema:"draft to send: its full id as save_draft or save_reply_draft returned it"`
}

// saveDraftInput is the input of send_message and the option that only a saved draft
// has. It is a type of its own so that send_message does not take the option.
type saveDraftInput struct {
	sendInput
	NoSignature bool `json:"no_signature,omitempty" jsonschema:"leave out the signature of the sending address and Proton's footer; absent or false keeps what Proton adds"`
}

// saveReplyInput is the same for save_reply_draft and reply_to_message.
type saveReplyInput struct {
	replyInput
	NoSignature bool `json:"no_signature,omitempty" jsonschema:"leave out the signature of the sending address and Proton's footer; absent or false keeps what Proton adds"`
}

// updateInput is what update_draft changes; a field left out is not changed.
type updateInput struct {
	ID                string   `json:"id" jsonschema:"draft to change: its full id as save_draft or save_reply_draft returned it"`
	From              string   `json:"from,omitempty" jsonschema:"sender address of the account: any address list_addresses shows, including a connected external address such as Gmail, or a name+tag@domain form of one of them; absent leaves the sender as it is"`
	To                []string `json:"to,omitempty" jsonschema:"recipient addresses; replace the whole list of the draft"`
	CC                []string `json:"cc,omitempty" jsonschema:"copy recipient addresses; replace the whole list of the draft"`
	BCC               []string `json:"bcc,omitempty" jsonschema:"blind copy recipient addresses; replace the whole list of the draft"`
	Subject           string   `json:"subject,omitempty" jsonschema:"new subject line; for a reply draft it takes the draft out of the thread of the message it answers"`
	Body              string   `json:"body,omitempty" jsonschema:"new message text; replaces the whole text, the quoted original and any signature included"`
	Attachments       []string `json:"attachments,omitempty" jsonschema:"paths of local files to attach, in addition to the draft's attachments"`
	RemoveAttachments []string `json:"remove_attachments,omitempty" jsonschema:"attachments to remove from the draft, each by file name or by attachment id"`
}

func (b *backend) saveDraft(ctx context.Context, _ *mcp.CallToolRequest, in saveDraftInput) (*mcp.CallToolResult, any, error) {
	cmd, err := b.cmd.DraftCreate(protoncmd.SendSpec{
		From: in.From, To: in.To, CC: in.CC, BCC: in.BCC, Subject: in.Subject, Body: in.Body, Attach: in.Attachments, NoSignature: in.NoSignature,
	})
	if err != nil {
		return nil, nil, err
	}
	return b.idResult(ctx, cmd, protonerr.ParseDraftCreated)
}

// updateDraft changes the draft in.ID with one "drafts update" and reads the draft
// back. What the builder refuses is refused before anything runs. The run is never
// repeated.
func (b *backend) updateDraft(ctx context.Context, req *mcp.CallToolRequest, in updateInput) (*mcp.CallToolResult, any, error) {
	// A field that was sent empty is not "left out": it would be missing from the command
	// and the old value kept, with a success (a body that is empty would leave the old text
	// in a draft that is then sent). The arguments as they came tell the two apart.
	var sent map[string]json.RawMessage
	if err := json.Unmarshal(req.Params.Arguments, &sent); err != nil {
		return nil, nil, fmt.Errorf("the arguments of update_draft are not a JSON object: %w", err)
	}
	for _, name := range []string{"from", "subject", "body"} {
		if string(sent[name]) == `""` {
			return nil, nil, fmt.Errorf("%s is empty: an update cannot empty a field, leave it out to keep it", name)
		}
	}
	// An empty list is not "none": it would be left out of the command and the old
	// recipients kept, with a success. Clearing a list is not offered, so it is refused.
	for name, list := range map[string][]string{"to": in.To, "cc": in.CC, "bcc": in.BCC} {
		if list != nil && len(list) == 0 {
			return nil, nil, fmt.Errorf("%s is an empty list: a recipient list cannot be emptied by update_draft, leave it out to keep it", name)
		}
	}
	cmd, err := b.cmd.DraftUpdate(in.ID, protoncmd.UpdateSpec{
		From: in.From, To: in.To, CC: in.CC, BCC: in.BCC, Subject: in.Subject, Body: in.Body, Attach: in.Attachments, Detach: in.RemoveAttachments,
	})
	if err != nil {
		return nil, nil, err
	}
	_, err = b.runParsed(ctx, cmd, func(code int, stdout, stderr []byte) (protonerr.Result, error) {
		return protonerr.ParseDraftUpdated(code, stdout, stderr, in.ID)
	})
	if err != nil {
		return nil, nil, fmt.Errorf("%w; nothing was sent, and the draft %s may be unchanged or changed in part (attachments are removed before the text is saved): read it with get_message", err, in.ID)
	}
	r, err := b.readMessage(ctx, in.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("%w; the draft %s was updated and only the read back failed: read it with get_message", err, in.ID)
	}
	out, err := json.Marshal(struct {
		draftResult
		Subject string `json:"subject"`
	}{draftResult{"updated", in.ID, r.addresses}, r.Subject})
	if err != nil {
		return nil, nil, err
	}
	return textResult(out), nil, nil
}

func (b *backend) sendDraft(ctx context.Context, _ *mcp.CallToolRequest, in sendDraftInput) (*mcp.CallToolResult, any, error) {
	r, err := b.sendRun(ctx, in.ID)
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
