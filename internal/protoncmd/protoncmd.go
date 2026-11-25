package protoncmd

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

// Name identifies one command of the fixed map.
type Name string

// The stage-1 commands. MessagesBodyText is the second call that reads a
// message as text: the JSON of "messages get" always holds the body in its
// original MIME type.
const (
	MessagesList       Name = "messages-list"
	MessagesGet        Name = "messages-get"
	MessagesBodyText   Name = "messages-body-text"
	FoldersList        Name = "folders-list"
	LabelsList         Name = "labels-list"
	AddressesList      Name = "addresses-list"
	AttachmentDownload Name = "attachment-download"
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
