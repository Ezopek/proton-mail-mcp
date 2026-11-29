package protoncmd

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

// Name identifies one command of the fixed map.
type Name string

// The commands of the map. MessagesBodyText is the second call that reads a
// message as text: the JSON of "messages get" always holds the body in its
// original MIME type. The first seven read; the next eight are stage 2 and change
// the mailbox (move, label, unlabel, mark, trash) or send mail (send, reply); the
// next three are stage 3 and make drafts (create, reply as a draft) or send one
// (drafts send); the next eight are stage 5 and manage the account's filters; the
// next one is stage 6 and changes a draft that is already saved (drafts update); the
// last two are the stage-6 filters written as a Sieve script (create and update, with
// the script on standard input). There is no entry for deleting, emptying or listing
// drafts, for deleting a filter, or for settings other than the three lists and the
// filters.
const (
	MessagesList       Name = "messages-list"
	MessagesGet        Name = "messages-get"
	MessagesBodyText   Name = "messages-body-text"
	FoldersList        Name = "folders-list"
	LabelsList         Name = "labels-list"
	AddressesList      Name = "addresses-list"
	AttachmentDownload Name = "attachment-download"

	MessagesMove       Name = "messages-move"
	MessagesLabel      Name = "messages-label"
	MessagesUnlabel    Name = "messages-unlabel"
	MessagesMarkRead   Name = "messages-mark-read"
	MessagesMarkUnread Name = "messages-mark-unread"
	MessagesTrash      Name = "messages-trash"
	MessagesSend       Name = "messages-send"
	MessagesReply      Name = "messages-reply"

	DraftsCreate       Name = "drafts-create"
	MessagesReplyDraft Name = "messages-reply-draft"
	DraftsSend         Name = "drafts-send"

	FiltersList    Name = "filters-list"
	FiltersGet     Name = "filters-get"
	FiltersCreate  Name = "filters-create"
	FiltersUpdate  Name = "filters-update"
	FiltersEnable  Name = "filters-enable"
	FiltersDisable Name = "filters-disable"
	FiltersReorder Name = "filters-reorder"
	FiltersApply   Name = "filters-apply"

	DraftsUpdate Name = "drafts-update"

	FiltersCreateSieve Name = "filters-create-sieve"
	FiltersUpdateSieve Name = "filters-update-sieve"
)

// paths is the command map: the words that follow the program name.
var paths = map[Name][]string{
	MessagesList:       {"mail", "messages", "list"},
	MessagesGet:        {"mail", "messages", "get"},
	MessagesBodyText:   {"mail", "messages", "get"},
	FoldersList:        {"mail", "settings", "folders", "list"},
	LabelsList:         {"mail", "settings", "labels", "list"},
	AddressesList:      {"mail", "settings", "addresses", "list"},
	AttachmentDownload: {"mail", "messages", "attachments", "download"},

	MessagesMove:       {"mail", "messages", "move"},
	MessagesLabel:      {"mail", "messages", "label"},
	MessagesUnlabel:    {"mail", "messages", "unlabel"},
	MessagesMarkRead:   {"mail", "messages", "mark", "read"},
	MessagesMarkUnread: {"mail", "messages", "mark", "unread"},
	MessagesTrash:      {"mail", "messages", "trash"},
	MessagesSend:       {"mail", "messages", "send"},
	MessagesReply:      {"mail", "messages", "reply"},

	DraftsCreate:       {"mail", "drafts", "create"},
	MessagesReplyDraft: {"mail", "messages", "reply"},
	DraftsSend:         {"mail", "drafts", "send"},

	FiltersList:    {"mail", "settings", "filters", "list"},
	FiltersGet:     {"mail", "settings", "filters", "get"},
	FiltersCreate:  {"mail", "settings", "filters", "create"},
	FiltersUpdate:  {"mail", "settings", "filters", "update"},
	FiltersEnable:  {"mail", "settings", "filters", "enable"},
	FiltersDisable: {"mail", "settings", "filters", "disable"},
	FiltersReorder: {"mail", "settings", "filters", "reorder"},
	FiltersApply:   {"mail", "settings", "filters", "apply"},

	DraftsUpdate: {"mail", "drafts", "update"},

	FiltersCreateSieve: {"mail", "settings", "filters", "create"},
	FiltersUpdateSieve: {"mail", "settings", "filters", "update"},
}

// Paths returns a copy of the command map.
func Paths() map[Name][]string {
	out := make(map[Name][]string, len(paths))
	for n, p := range paths {
		out[n] = slices.Clone(p)
	}
	return out
}

// Builder builds the argument lists for one profile of the backend.
type Builder struct {
	// Profile is passed as --profile=; empty leaves the choice to the backend
	// (its profile "default").
	Profile string
}

// ListFilter holds what the list command is asked for. A zero field is left
// out, so the backend's own default applies; in particular Limit 0 means the
// backend's page size, never "all of them".
type ListFilter struct {
	Folder  string
	From    string
	Keyword string
	After   string // YYYY-MM-DD
	Before  string // YYYY-MM-DD
	Unread  bool
	Limit   int
	Page    int
}

// ErrEmpty is returned for an empty message, attachment or directory value.
var ErrEmpty = errors.New("protoncmd: an empty value where a reference is required")

// ErrNotID is returned for a message reference that is not a full message id. The
// backend takes anything else for text to search for (a subject, a word) and acts
// on the message that matches, or on a short form it may complete from a cache;
// a command that changes a message must not be able to hit a message by luck.
var ErrNotID = errors.New("protoncmd: a message reference that is not a full message id")

// ErrNoRecipient is returned for a message with no To, Cc or Bcc address.
var ErrNoRecipient = errors.New("protoncmd: a message with no recipient")

// ErrNoSignatureOnSend is returned for a message that sends and is asked to leave
// the signature out: the option is for the two commands that save a draft only.
var ErrNoSignatureOnSend = errors.New("protoncmd: no-signature is offered for drafts only, not for a message that is sent")

// ErrNoChange is returned for a draft update that names nothing to change.
var ErrNoChange = errors.New("protoncmd: a draft update that changes nothing")

// ErrNegative is returned for a negative limit or page.
var ErrNegative = errors.New("protoncmd: a negative limit or page")

// List builds "messages list" (and, with Keyword, the search).
func (b Builder) List(f ListFilter) ([]string, error) {
	if f.Limit < 0 || f.Page < 0 {
		return nil, ErrNegative
	}
	var flags []string
	for _, v := range []struct{ name, value string }{
		{"folder", f.Folder}, {"from", f.From}, {"keyword", f.Keyword}, {"after", f.After}, {"before", f.Before},
	} {
		if v.value != "" {
			flags = append(flags, "--"+v.name+"="+v.value)
		}
	}
	if f.Unread {
		flags = append(flags, "--unread=true")
	}
	if f.Limit != 0 {
		flags = append(flags, "--limit="+strconv.Itoa(f.Limit))
	}
	if f.Page != 0 {
		flags = append(flags, "--page="+strconv.Itoa(f.Page))
	}
	return b.build(MessagesList, "json", flags), nil
}

// Get builds "messages get" for the JSON read of one message.
func (b Builder) Get(ref string) ([]string, error) {
	if ref == "" {
		return nil, ErrEmpty
	}
	return b.build(MessagesGet, "json", nil, ref), nil
}

// BodyText builds the second "messages get": the body alone, as text.
func (b Builder) BodyText(ref string) ([]string, error) {
	if ref == "" {
		return nil, ErrEmpty
	}
	return b.build(MessagesBodyText, "text", []string{"--render=text", "--body-only=true"}, ref), nil
}

// Folders builds "settings folders list".
func (b Builder) Folders() []string { return b.build(FoldersList, "json", nil) }

// Labels builds "settings labels list".
func (b Builder) Labels() []string { return b.build(LabelsList, "json", nil) }

// Addresses builds "settings addresses list".
func (b Builder) Addresses() []string { return b.build(AddressesList, "json", nil) }

// Download builds the download of one attachment into destDir. The backend
// writes to its working directory without --dest-dir, so destDir is required;
// there is no builder for --dest or --force.
func (b Builder) Download(messageRef, attachmentRef, destDir string) ([]string, error) {
	if messageRef == "" || attachmentRef == "" || destDir == "" {
		return nil, ErrEmpty
	}
	return b.build(AttachmentDownload, "json", []string{"--dest-dir=" + destDir}, messageRef, attachmentRef), nil
}

// Command is one run of the backend: the argument list and what goes to its
// standard input. A message body is only ever in Stdin, never in Argv, and the
// two travel together so that a caller cannot send the argument list without it.
type Command struct {
	Argv  []string
	Stdin string
}

// fullID reports whether s is a full message id, by the rule the pinned backend
// uses to tell one from text (internal/ref/id.go, Full): 60 or more URL-safe
// base64 characters ending in "==", or exactly 22 of them, or exactly 32 lower
// case letters and digits.
func fullID(s string) bool {
	if len(s) >= 60 && strings.HasSuffix(s, "==") {
		return urlSafe(s)
	}
	if len(s) == 22 {
		return urlSafe(s)
	}
	if len(s) == 32 {
		return lowerAlnum(s)
	}
	return false
}

func urlSafe(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '=')
	})
}

func lowerAlnum(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') })
}

// checkID refuses an empty reference and a reference that is not a full id.
func checkID(s string) error {
	if s == "" {
		return ErrEmpty
	}
	if !fullID(s) {
		return ErrNotID
	}
	return nil
}

// CheckIDs refuses what byIDs refuses: no ids, an empty id, or anything that is
// not a full message id. A caller that has to read something before it can build
// the command uses it to refuse bad ids first.
func CheckIDs(ids []string) error {
	if len(ids) == 0 {
		return ErrEmpty
	}
	for _, id := range ids {
		if err := checkID(id); err != nil {
			return err
		}
	}
	return nil
}

// byIDs builds a command that acts on messages named by full id and by nothing else:
// the backend's filter flags (--from, --unread, --older-than ...), --all and
// --yes have no builder, so a message is never chosen by a rule and nothing is
// confirmed in advance.
func (b Builder) byIDs(name Name, flags []string, ids []string) ([]string, error) {
	if err := CheckIDs(ids); err != nil {
		return nil, err
	}
	return b.build(name, "json", flags, ids...), nil
}

// Move builds "messages move": the messages go into folder, a system folder
// (inbox, archive, spam, trash) or one of the account's own, by name or id.
func (b Builder) Move(folder string, ids ...string) ([]string, error) {
	if folder == "" {
		return nil, ErrEmpty
	}
	return b.byIDs(MessagesMove, []string{"--into=" + folder}, ids)
}

// Label builds "messages label": the label, by name or id, is attached.
func (b Builder) Label(label string, ids ...string) ([]string, error) {
	if label == "" {
		return nil, ErrEmpty
	}
	return b.byIDs(MessagesLabel, []string{"--label=" + label}, ids)
}

// Unlabel builds "messages unlabel": the label is detached.
func (b Builder) Unlabel(label string, ids ...string) ([]string, error) {
	if label == "" {
		return nil, ErrEmpty
	}
	return b.byIDs(MessagesUnlabel, []string{"--label=" + label}, ids)
}

// MarkRead builds "messages mark read".
func (b Builder) MarkRead(ids ...string) ([]string, error) {
	return b.byIDs(MessagesMarkRead, nil, ids)
}

// MarkUnread builds "messages mark unread".
func (b Builder) MarkUnread(ids ...string) ([]string, error) {
	return b.byIDs(MessagesMarkUnread, nil, ids)
}

// Trash builds "messages trash": the messages move to the trash, where Proton
// keeps them. There is no builder that deletes anything for good.
func (b Builder) Trash(ids ...string) ([]string, error) {
	return b.byIDs(MessagesTrash, nil, ids)
}

// SendSpec is a new message. Attach holds paths of local files, passed to the
// backend as given: it opens them, and there is no restriction on where they are.
type SendSpec struct {
	From        string // an address of the account, by address or id; empty means the primary one
	To, CC, BCC []string
	Subject     string
	Body        string
	Attach      []string
	// NoSignature leaves out the address's signature and Proton's footer, which the
	// backend otherwise adds. Only DraftCreate takes it; Send refuses it.
	NoSignature bool
}

// Send builds "messages send". The body is Stdin, read by the backend from
// "--body=-"; every other value follows its flag in the one argument. It refuses
// NoSignature: the option is for a draft that is saved.
func (b Builder) Send(m SendSpec) (Command, error) {
	if m.NoSignature {
		return Command{}, ErrNoSignatureOnSend
	}
	return b.compose(MessagesSend, m)
}

// DraftCreate builds "drafts create": the same message as Send, saved in Drafts
// and not sent. It refuses what Send refuses, so a draft always has a subject, a
// body and an address to go to, and "drafts send" can send it as it stands.
func (b Builder) DraftCreate(m SendSpec) (Command, error) { return b.compose(DraftsCreate, m) }

// compose builds a command that makes a new message from a SendSpec.
func (b Builder) compose(name Name, m SendSpec) (Command, error) {
	if m.Subject == "" || m.Body == "" {
		return Command{}, ErrEmpty
	}
	if len(m.To)+len(m.CC)+len(m.BCC) == 0 {
		return Command{}, ErrNoRecipient
	}
	var flags []string
	if m.From != "" {
		flags = append(flags, "--from="+m.From)
	}
	for _, g := range []struct {
		name   string
		values []string
	}{{"to", m.To}, {"cc", m.CC}, {"bcc", m.BCC}} {
		var err error
		if flags, err = appendEach(flags, g.name, g.values); err != nil {
			return Command{}, err
		}
	}
	flags = append(flags, "--subject="+m.Subject, "--body=-")
	flags, err := appendEach(flags, "attach", m.Attach)
	if err != nil {
		return Command{}, err
	}
	if m.NoSignature {
		flags = append(flags, "--no-signature=true")
	}
	return Command{Argv: b.build(name, "json", flags), Stdin: m.Body}, nil
}

// ReplySpec is the text and the options of a reply. Who it goes to is the
// backend's to derive from the message: the sender, or with Everyone all who were
// on it.
type ReplySpec struct {
	// From is an address of the account, by address or by id. Empty means the
	// address the message arrived on, as the backend works it out from the
	// message's X-Original-To header; a caller that has the message's address_id
	// passes it here, and the backend then sends from that very address.
	From     string
	Body     string
	Attach   []string
	Everyone bool
	// NoSignature leaves out the address's signature and Proton's footer. Only
	// ReplyDraft takes it; Reply refuses it.
	NoSignature bool
}

// Reply builds "messages reply" to one message, named by its full id. The body is Stdin, as for Send.
// It always sends: it never has --draft. Like every reply it is plain text. It
// refuses NoSignature: the option is for a reply that is saved as a draft.
func (b Builder) Reply(ref string, r ReplySpec) (Command, error) {
	if r.NoSignature {
		return Command{}, ErrNoSignatureOnSend
	}
	return b.answer(MessagesReply, ref, r, nil)
}

// ReplyDraft builds "messages reply --draft": the same reply, saved in Drafts
// instead of sent. It is a builder of its own, and not an option of Reply, so
// that no value of ReplySpec can turn a draft into a sent message or back: the
// backend sets the parent of the draft, so it lies in the thread of the message
// it answers (docs/decisions.md, F11).
func (b Builder) ReplyDraft(ref string, r ReplySpec) (Command, error) {
	return b.answer(MessagesReplyDraft, ref, r, []string{"--draft=true"})
}

// answer builds a reply; extra are flags that follow --everyone. A reply is
// always plain text: without --html=false the backend answers in the format of
// the message it answers (its flag is "default: match the original", and it is
// told apart from "not given" by whether the flag was passed), so a reply to an
// HTML message would be composed as HTML.
func (b Builder) answer(name Name, ref string, r ReplySpec, extra []string) (Command, error) {
	if err := checkID(ref); err != nil {
		return Command{}, err
	}
	if r.Body == "" {
		return Command{}, ErrEmpty
	}
	var flags []string
	if r.From != "" {
		flags = append(flags, "--from="+r.From)
	}
	flags = append(flags, "--body=-", "--html=false")
	flags, err := appendEach(flags, "attach", r.Attach)
	if err != nil {
		return Command{}, err
	}
	if r.Everyone {
		flags = append(flags, "--everyone=true")
	}
	if r.NoSignature {
		flags = append(flags, "--no-signature=true")
	}
	flags = append(flags, extra...)
	return Command{Argv: b.build(name, "json", flags, ref), Stdin: r.Body}, nil
}

// DraftSend builds "drafts send": the draft, named by its full id, goes out as it
// stands. There are no flags of its own: no schedule, no expiry, no password for
// outside recipients, no --yes.
func (b Builder) DraftSend(id string) ([]string, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	return b.build(DraftsSend, "json", nil, id), nil
}

// UpdateSpec is what "drafts update" is asked to replace. A field left empty is not
// passed, so the backend keeps what the draft has: there is no way to empty a field.
// To, CC and BCC each replace the whole list of the draft, they do not add to it;
// Attach adds files; Detach removes attachments, by name or by id.
type UpdateSpec struct {
	From        string // an address of the account, by address or id
	Subject     string
	Body        string
	To, CC, BCC []string
	Attach      []string // paths of local files, as for Send
	Detach      []string
	// NoSignature is passed on as the backend takes it. The pinned backend reads it
	// on no code path of "drafts update" (docs/decisions.md): an update neither adds
	// a signature nor takes one out.
	NoSignature bool
}

// DraftUpdate builds "drafts update": the draft, named by its full id, gets what u
// names and keeps the rest. It refuses an update that names nothing, and an id that
// is not a full one: the backend takes anything else as words to search for in the
// Drafts folder. The body is Stdin, as for Send, and with it goes --html=false, so
// that the new text is plain text whatever format the draft had (docs/decisions.md);
// with no body there is no --html, so a draft is never switched to another format by
// a change of its subject.
func (b Builder) DraftUpdate(id string, u UpdateSpec) (Command, error) {
	if err := checkID(id); err != nil {
		return Command{}, err
	}
	if u.From == "" && u.Subject == "" && u.Body == "" && len(u.To)+len(u.CC)+len(u.BCC)+len(u.Attach)+len(u.Detach) == 0 {
		return Command{}, ErrNoChange
	}
	var flags []string
	if u.From != "" {
		flags = append(flags, "--from="+u.From)
	}
	for _, g := range []struct {
		name   string
		values []string
	}{{"to", u.To}, {"cc", u.CC}, {"bcc", u.BCC}} {
		var err error
		if flags, err = appendEach(flags, g.name, g.values); err != nil {
			return Command{}, err
		}
	}
	if u.Subject != "" {
		flags = append(flags, "--subject="+u.Subject)
	}
	if u.Body != "" {
		flags = append(flags, "--body=-", "--html=false")
	}
	for _, g := range []struct {
		name   string
		values []string
	}{{"attach", u.Attach}, {"detach", u.Detach}} {
		var err error
		if flags, err = appendEach(flags, g.name, g.values); err != nil {
			return Command{}, err
		}
	}
	if u.NoSignature {
		flags = append(flags, "--no-signature=true")
	}
	return Command{Argv: b.build(DraftsUpdate, "json", flags, id), Stdin: u.Body}, nil
}

// appendEach adds one --name=value for every value; an empty value is refused.
func appendEach(flags []string, name string, values []string) ([]string, error) {
	for _, v := range values {
		if v == "" {
			return nil, ErrEmpty
		}
		flags = append(flags, "--"+name+"="+v)
	}
	return flags, nil
}

// build is the one place that assembles an argument list: the command words,
// the common flags, the profile, the command's own flags, and after "--" the
// positional values. It is also the one place that adds --dry-run, to both
// reads of a message.
func (b Builder) build(name Name, output string, flags []string, positional ...string) []string {
	argv := slices.Clone(paths[name])
	argv = append(argv, "--output="+output, "--quiet=true", "--no-input=true", "--no-log=true")
	if b.Profile != "" {
		argv = append(argv, "--profile="+b.Profile)
	}
	argv = append(argv, flags...)
	switch name {
	case MessagesGet, MessagesBodyText:
		argv = append(argv, "--dry-run=true")
	}
	if len(positional) > 0 {
		argv = append(argv, "--")
		argv = append(argv, positional...)
	}
	return argv
}

// Flags returns the long flags (--name) that argv carries before its "--", for
// a check against the help text of the backend.
func Flags(argv []string) []string {
	var out []string
	for _, a := range argv {
		if a == "--" {
			break
		}
		if name, _, _ := strings.Cut(a, "="); strings.HasPrefix(name, "--") {
			out = append(out, name)
		}
	}
	return out
}
