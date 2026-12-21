// Package protonerr turns what one run of the backend produced, its exit
// code, stdout and stderr, into either the first JSON value it printed or an
// error that a tool returns to the model. A run that did not clearly succeed is
// never an empty result.
package protonerr

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Kind is the category of a failed run.
type Kind string

// The categories. Auth, NotFound and Network are the three the model can act
// on; everything else the backend can say is Other and carries its exit code.
// EmptyOutput and BadOutput are runs that exited 0 without a usable answer.
const (
	Auth        Kind = "auth"
	NotFound    Kind = "not-found"
	Network     Kind = "network"
	Other       Kind = "other"
	EmptyOutput Kind = "empty-output"
	BadOutput   Kind = "bad-output"
	// OutcomeUnknown is a send or a reply that may have been submitted before it
	// failed, or whose success could not be read. See ParseSend.
	OutcomeUnknown Kind = "outcome-unknown"
	// Unconfirmed is a change (exit 9) that may have reached Proton without an
	// answer: it may or may not have been made. See failure.
	Unconfirmed Kind = "unconfirmed"
)

// Error is a failed run.
type Error struct {
	Kind Kind
	Code int    // the exit code of the run
	Line string // the first "Error:" line of stderr, without the prefix
	// DraftID is the draft that "drafts send" was asked to send, set on an
	// OutcomeUnknown of that command and on no other error. The draft is kept by a
	// failed send (docs/decisions.md, F12): if the message went out it is in Sent
	// under this id, and if not it is still in Drafts under it.
	DraftID string
	// SignIn, when set on an Auth error, is how to sign in again: the command and
	// the state directory the server used. Empty leaves the generic advice.
	SignIn string
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s; proton said: %s", e.what(), e.Line)
}

// what is the part of the message that depends on the kind and the code. The
// exit codes are those of proton-cli (docs/using/output.md).
func (e *Error) what() string {
	switch e.Kind {
	case Auth:
		if e.SignIn != "" {
			return "proton is not signed in or the session has expired (exit 2); " + e.SignIn
		}
		return "proton is not signed in or the session has expired (exit 2); sign in again with `proton-mail-mcp login --profile NAME`"
	case NotFound:
		// The backend's refusal of a sender it cannot send from (exit 3 too) is about
		// the from address, not about a message, folder or label.
		if strings.Contains(strings.ToLower(e.Line), "can send mail") {
			return "proton refused the sender address (from): it is not an address of this account that can send mail (exit 3)"
		}
		return "proton found no such message, attachment, folder or label (exit 3)"
	case Network:
		return "proton could not reach the server, or the server refused the request or limited it (exit 5)"
	case EmptyOutput:
		return "proton exited 0 but printed nothing"
	case BadOutput:
		return "proton exited 0 but its output is not JSON of the expected shape"
	case Unconfirmed:
		return "proton did not confirm the change (exit 9): it may or may not have been made; check the current state of the messages, drafts, folders or labels concerned before trying again, and do not repeat it blindly"
	case OutcomeUnknown:
		if e.DraftID != "" {
			return fmt.Sprintf("the outcome of the send is unknown (%s): the message may have been sent; check Sent and Drafts for the draft %s: if it is still in Drafts it was not sent, and the retry is send_draft with that id; if it is in Sent it went out, and sending it again would be a duplicate", e.how(), e.DraftID)
		}
		return fmt.Sprintf("the outcome of the send is unknown (%s): the message may have been sent; check the Sent folder before trying again", e.how())
	}
	return fmt.Sprintf("proton failed with exit code %d (%s)", e.Code, codeName(e.Code))
}

// how says, for an unknown outcome, what the run did.
func (e *Error) how() string {
	if e.Code < 0 {
		return "proton was stopped before it finished"
	}
	if e.Code == 0 {
		return "proton exited 0 but its output could not be read"
	}
	return fmt.Sprintf("proton exited with code %d", e.Code)
}

// codeName names the exit codes that map to Other.
func codeName(code int) string {
	switch code {
	case 1:
		return "invalid use"
	case 4:
		return "ambiguous reference or conflict"
	case 6:
		return "refused by the confirmation policy"
	case 7:
		return "internal error"
	case 8:
		return "unsupported"
	case 9:
		return "change not confirmed"
	case 130:
		return "interrupted"
	}
	return "unknown code"
}

// Parse judges one finished run of a command that prints JSON. For exit 0 it
// returns the first JSON value on stdout, which must be an object or an array;
// further values are ignored (a read of a message that answers an invitation
// prints a second object). For any other exit, or an exit 0 without such a
// value, it returns an *Error.
func Parse(code int, stdout, stderr []byte) (json.RawMessage, error) {
	v, e := parse(code, stdout, stderr)
	if e != nil {
		return nil, e
	}
	return v, nil
}

func parse(code int, stdout, stderr []byte) (json.RawMessage, *Error) {
	line := firstErrorLine(stderr)
	if code != 0 {
		return nil, failure(code, line)
	}
	trimmed := bytes.TrimSpace(stdout)
	if len(trimmed) == 0 {
		return nil, &Error{Kind: EmptyOutput, Code: 0, Line: line}
	}
	if trimmed[0] != '{' && trimmed[0] != '[' {
		return nil, &Error{Kind: BadOutput, Code: 0, Line: line}
	}
	var v json.RawMessage
	if err := json.NewDecoder(bytes.NewReader(trimmed)).Decode(&v); err != nil {
		return nil, &Error{Kind: BadOutput, Code: 0, Line: line}
	}
	return v, nil
}

// Text judges one finished run of a command that prints text, the body of a
// message. An empty body is a body; only the exit code can make it an error.
func Text(code int, stdout, stderr []byte) (string, error) {
	if code != 0 {
		return "", failure(code, firstErrorLine(stderr))
	}
	return string(stdout), nil
}

// failure maps a nonzero exit code.
func failure(code int, line string) *Error {
	switch code {
	case 2:
		return &Error{Kind: Auth, Code: code, Line: line}
	case 3:
		return &Error{Kind: NotFound, Code: code, Line: line}
	case 5:
		return &Error{Kind: Network, Code: code, Line: line}
	case 9:
		return &Error{Kind: Unconfirmed, Code: code, Line: line}
	}
	return &Error{Kind: Other, Code: code, Line: line}
}

// noMessage stands for a run that wrote nothing to stderr.
const noMessage = "(no message on stderr)"

// firstErrorLine returns the first stderr line that starts with "Error:", with
// the prefix removed. When there is none, it is the first non-empty line, and
// when stderr is empty a fixed note.
func firstErrorLine(stderr []byte) string {
	var first string
	for _, l := range strings.Split(string(stderr), "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(l, "Error:"); ok {
			if msg := strings.TrimSpace(rest); msg != "" {
				return msg
			}
			continue
		}
		if first == "" {
			first = l
		}
	}
	if first == "" {
		return noMessage
	}
	return first
}

// Result is the object a command that changes things prints (the backend's
// "result": action, count, dry_run, kind, ids, name).
type Result struct {
	Action string
	// Count is how many things the change reached. For a change of several messages
	// it can be below the number asked for: the backend then exits 0, names the ones
	// it refused only on stderr, and lists in IDs the ones it changed.
	Count int
	IDs   []string
	Name  string
	// Kind is what the backend says the result is about: "message", "draft".
	Kind string
}

// ParseResult judges one finished run of a command that changes things and
// prints its result as JSON. Besides what Parse refuses, it refuses JSON that is
// not a result of the given action (it needs all of action, count and dry_run,
// which the backend always prints), and a result of a dry run, which changed
// nothing.
func ParseResult(code int, stdout, stderr []byte, action string) (Result, error) {
	r, e := parseResult(code, stdout, stderr, action)
	if e != nil {
		return Result{}, e
	}
	return r, nil
}

func parseResult(code int, stdout, stderr []byte, action string) (Result, *Error) {
	v, e := parse(code, stdout, stderr)
	if e != nil {
		return Result{}, e
	}
	var r struct {
		Action string   `json:"action"`
		Count  *int     `json:"count"`
		DryRun *bool    `json:"dry_run"`
		IDs    []string `json:"ids"`
		Name   string   `json:"name"`
		Kind   string   `json:"kind"`
	}
	if v[0] != '{' || json.Unmarshal(v, &r) != nil || r.Action != action || r.Count == nil || *r.Count < 0 || r.DryRun == nil || *r.DryRun {
		return Result{}, &Error{Kind: BadOutput, Code: 0, Line: firstErrorLine(stderr)}
	}
	return Result{Action: r.Action, Count: *r.Count, IDs: r.IDs, Name: r.Name, Kind: r.Kind}, nil
}

// notSubmitted are the exit codes of a send that failed before Proton accepted
// the message, or that Proton answered with a refusal: 1 (a mistake in the
// command, or a client error of the API), 2 (not signed in, or the session was
// refused), 3 (no such message or address), 4 (ambiguous, or a conflict), 6
// (refused by the confirmation policy) and 8 (unsupported). Every one of them is
// decided before the request to send goes out, or by an answer to it that says
// no.
var notSubmitted = []int{1, 2, 3, 4, 6, 8}

// ParseSend judges one finished run of "messages send" or "messages reply",
// which print the result "sent" for one message. It is stricter than
// ParseResult about what it may call a failure, because a failure after the
// request to send went out leaves the message possibly sent: the network failed
// or timed out after the request (exit 5, which is also the answer to a server
// error or a limit), the backend failed on something it did not expect (exit 7),
// it was interrupted (130) or killed (a negative code), it exited with a code it
// does not use, or it exited 0 and printed something unreadable. All of those are
// OutcomeUnknown, whose message says to check the Sent folder before trying
// again. Only a failure of a kind that happens before the request, or that is a
// refusal by Proton, is a plain error.
func ParseSend(code int, stdout, stderr []byte) (Result, error) {
	return parseSend(code, stdout, stderr, true, "")
}

// ParseSendDraft judges one finished run of "drafts send", which prints the same
// result "sent" as ParseSend with the id of the draft it sent, which must be
// draftID: a result for another message is not the result of that very command.
// What may be called a failure is as for ParseSend, and for the same reason: the
// draft is posted in one request, and a failure after it went out leaves the
// message possibly sent. Unlike a one-shot send, a failed "drafts send" keeps the
// draft, so an unknown outcome names draftID in its error (Error.DraftID and its
// text): the caller can look for that message in Sent and, failing that, in Drafts.
func ParseSendDraft(code int, stdout, stderr []byte, draftID string) (Result, error) {
	return parseSend(code, stdout, stderr, false, draftID)
}

// parseSend is ParseSend when anyID is set; otherwise the result must name the
// one id want (an empty want then matches nothing, as no result has an empty id).
func parseSend(code int, stdout, stderr []byte, anyID bool, want string) (Result, error) {
	r, e := parseResult(code, stdout, stderr, "sent")
	if e == nil && (r.Kind != "message" || r.Count != 1 || len(r.IDs) != 1 || r.IDs[0] == "" || (!anyID && r.IDs[0] != want)) {
		e = &Error{Kind: BadOutput, Code: 0, Line: firstErrorLine(stderr)}
	}
	if e == nil {
		return r, nil
	}
	if slices.Contains(notSubmitted, code) {
		return Result{}, e
	}
	unknown := &Error{Kind: OutcomeUnknown, Code: code, Line: e.Line}
	if !anyID {
		unknown.DraftID = want
	}
	return Result{}, unknown
}

// ParseDraftCreated judges one finished run of "drafts create", which prints
// the result "created" for one draft; ParseDraftSaved judges one of
// "messages reply --draft", which prints "saved". Neither sends anything, so a
// failure of either is a plain error of the usual kinds, never OutcomeUnknown:
// even when the run failed after Proton had made the draft (docs/decisions.md,
// F12), the worst that is left is a draft in Drafts. Besides what ParseResult
// refuses, each refuses a result that does not name exactly one new draft.
func ParseDraftCreated(code int, stdout, stderr []byte) (Result, error) {
	return parseDraft(code, stdout, stderr, "created")
}

// ParseDraftSaved is ParseDraftCreated for "messages reply --draft".
func ParseDraftSaved(code int, stdout, stderr []byte) (Result, error) {
	return parseDraft(code, stdout, stderr, "saved")
}

// ParseDraftUpdated is ParseDraftCreated for "drafts update", which prints the result
// "updated" for the one draft it was given: the id it names must be draftID, the
// draft is rewritten in place and keeps its id (docs/decisions.md, F15). It sends
// nothing either, so a failure of it is a plain error.
func ParseDraftUpdated(code int, stdout, stderr []byte, draftID string) (Result, error) {
	r, err := parseDraft(code, stdout, stderr, "updated")
	if err == nil && r.IDs[0] != draftID {
		return Result{}, &Error{Kind: BadOutput, Code: 0, Line: firstErrorLine(stderr)}
	}
	return r, err
}

func parseDraft(code int, stdout, stderr []byte, action string) (Result, error) {
	r, e := parseResult(code, stdout, stderr, action)
	if e == nil && (r.Kind != "draft" || r.Count != 1 || len(r.IDs) != 1 || r.IDs[0] == "") {
		e = &Error{Kind: BadOutput, Code: 0, Line: firstErrorLine(stderr)}
	}
	if e != nil {
		return Result{}, e
	}
	return r, nil
}
