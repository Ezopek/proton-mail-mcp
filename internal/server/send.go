package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ezopek/proton-mail-mcp/internal/protoncmd"
	"github.com/Ezopek/proton-mail-mcp/internal/protonerr"
)

// This file holds the tools that send through a draft: send_message and
// reply_to_message make a draft, read it back and send that very draft, and
// save_reply_draft makes and reads the draft of a reply and stops there. The
// recipients of a reply are the backend's to work out (a Reply-To of the message
// is not printed by "messages get"), so the draft is the one place where they can
// be seen before anything is sent, and what the tools return is what that read
// shows.

// addresses are the sender and the recipients of a message or a draft, as the
// addresses alone: a display name is set by whoever wrote the message and says
// nothing about where it goes.
type addresses struct {
	From string   `json:"from"`
	To   []string `json:"to"`
	CC   []string `json:"cc"`
	BCC  []string `json:"bcc"`
}

// draftResult is what the three tools that save or send a draft return: the action, the id of the draft
// (which is the id of the message once it is sent) and the addresses of the draft.
type draftResult struct {
	Action string `json:"action"`
	ID     string `json:"id"`
	addresses
}

// read is one message read with "messages get".
type read struct {
	addresses
	// Subject is the subject of the message or draft.
	Subject string
	// AddressID is the id of the address of the account the message was received
	// on, or sent from.
	AddressID string
}

// readMessage reads the message id with "messages get" and checks that it is that
// message and that it has a sender. A list of recipients that holds an entry with
// no address is an error, not a shorter list.
func (b *backend) readMessage(ctx context.Context, id string) (read, error) {
	argv, err := b.cmd.Get(id)
	if err != nil {
		return read{}, err
	}
	raw, err := b.json(ctx, argv)
	if err != nil {
		return read{}, err
	}
	type person struct {
		Address string
	}
	var m struct {
		ID        string   `json:"id"`
		AddressID string   `json:"address_id"`
		Subject   string   `json:"subject"`
		From      person   `json:"from"`
		To        []person `json:"to"`
		CC        []person `json:"cc"`
		BCC       []person `json:"bcc"`
	}
	if err := json.Unmarshal(raw, &m); err != nil || m.ID != id || m.From.Address == "" {
		return read{}, fmt.Errorf("proton returned for message %s something that is not that message with a sender", id)
	}
	r := read{AddressID: m.AddressID, Subject: m.Subject}
	r.From, r.To, r.CC, r.BCC = m.From.Address, []string{}, []string{}, []string{}
	for _, g := range []struct {
		from []person
		to   *[]string
	}{{m.To, &r.To}, {m.CC, &r.CC}, {m.BCC, &r.BCC}} {
		for _, p := range g.from {
			if p.Address == "" {
				return read{}, fmt.Errorf("proton returned for message %s a recipient with no address", id)
			}
			*g.to = append(*g.to, p.Address)
		}
	}
	return r, nil
}

// leftBehind says, of an error that came after a draft was saved and before the
// message went out, that the draft is still there and nothing was sent. An
// unknown outcome already names the draft and what to do, and stays as it is.
func leftBehind(err error, draftID string) error {
	var e *protonerr.Error
	if errors.As(err, &e) && e.Kind == protonerr.OutcomeUnknown {
		return err
	}
	return fmt.Errorf("%w; nothing was sent, and the draft %s stays in Drafts (send_draft with that id sends it)", err, draftID)
}

// draftOf reads the draft that was just saved under id and returns what it shows.
func (b *backend) draftOf(ctx context.Context, id string) (addresses, error) {
	r, err := b.readMessage(ctx, id)
	if err != nil {
		return addresses{}, leftBehind(err, id)
	}
	return r.addresses, nil
}

// sendRun runs "drafts send" for the draft id and judges the run: its result must
// be the send of that very draft. It is never repeated.
func (b *backend) sendRun(ctx context.Context, id string) (protonerr.Result, error) {
	argv, err := b.cmd.DraftSend(id)
	if err != nil {
		return protonerr.Result{}, err
	}
	return b.runParsed(ctx, protoncmd.Command{Argv: argv}, func(code int, stdout, stderr []byte) (protonerr.Result, error) {
		return protonerr.ParseSendDraft(code, stdout, stderr, id)
	})
}

// sendNow sends the draft id that a tool has just saved.
func (b *backend) sendNow(ctx context.Context, id string) error {
	_, err := b.sendRun(ctx, id)
	if err != nil {
		return leftBehind(err, id)
	}
	return nil
}

// reply saves the reply to in.ID as a draft and reads the draft back. Without a
// sender it passes the address id of the message, read from the message itself:
// the backend would otherwise work the sender out from the X-Original-To header,
// which whoever sent the message may have chosen (docs/decisions.md, F14).
func (b *backend) reply(ctx context.Context, in replyInput, noSignature bool) (id string, shown addresses, err error) {
	spec := protoncmd.ReplySpec{From: in.From, Body: in.Body, Attach: in.Attachments, Everyone: in.All, NoSignature: noSignature}
	// What the builder refuses is refused before the message is read.
	if _, err := b.cmd.ReplyDraft(in.ID, spec); err != nil {
		return "", addresses{}, err
	}
	if spec.From == "" {
		parent, err := b.readMessage(ctx, in.ID)
		if err != nil {
			return "", addresses{}, err
		}
		if parent.AddressID == "" {
			return "", addresses{}, fmt.Errorf("proton returned message %s with no address_id, so the sender of the reply is not known; give from", in.ID)
		}
		spec.From = parent.AddressID
	}
	cmd, err := b.cmd.ReplyDraft(in.ID, spec)
	if err != nil {
		return "", addresses{}, err
	}
	r, err := b.runParsed(ctx, cmd, protonerr.ParseDraftSaved)
	if err != nil {
		return "", addresses{}, err
	}
	id = r.IDs[0]
	shown, err = b.draftOf(ctx, id)
	return id, shown, err
}

func (b *backend) saveReplyDraft(ctx context.Context, _ *mcp.CallToolRequest, in saveReplyInput) (*mcp.CallToolResult, any, error) {
	id, shown, err := b.reply(ctx, in.replyInput, in.NoSignature)
	if err != nil {
		return nil, nil, err
	}
	return draftJSON("saved", id, shown)
}

func (b *backend) replyToMessage(ctx context.Context, _ *mcp.CallToolRequest, in replyInput) (*mcp.CallToolResult, any, error) {
	id, shown, err := b.reply(ctx, in, false)
	if err != nil {
		return nil, nil, err
	}
	if err := b.sendNow(ctx, id); err != nil {
		return nil, nil, err
	}
	return draftJSON("sent", id, shown)
}

func (b *backend) sendMessage(ctx context.Context, _ *mcp.CallToolRequest, in sendInput) (*mcp.CallToolResult, any, error) {
	cmd, err := b.cmd.DraftCreate(protoncmd.SendSpec{
		From: in.From, To: in.To, CC: in.CC, BCC: in.BCC, Subject: in.Subject, Body: in.Body, Attach: in.Attachments,
	})
	if err != nil {
		return nil, nil, err
	}
	r, err := b.runParsed(ctx, cmd, protonerr.ParseDraftCreated)
	if err != nil {
		return nil, nil, err
	}
	id := r.IDs[0]
	shown, err := b.draftOf(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if err := b.sendNow(ctx, id); err != nil {
		return nil, nil, err
	}
	return draftJSON("sent", id, shown)
}

func draftJSON(action, id string, shown addresses) (*mcp.CallToolResult, any, error) {
	out, err := json.Marshal(draftResult{Action: action, ID: id, addresses: shown})
	if err != nil {
		return nil, nil, err
	}
	return textResult(out), nil, nil
}
