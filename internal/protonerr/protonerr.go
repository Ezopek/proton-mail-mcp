// Package protonerr turns what one run of the backend produced, its exit
// code, stdout and stderr, into either the first JSON value it printed or an
// error that a tool returns to the model. A run that did not clearly succeed is
// never an empty result.
package protonerr

import (
	"bytes"
	"encoding/json"
	"fmt"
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
)

// maxLine caps the backend's message, in runes, so that a runaway line cannot
// fill a tool result.
const maxLine = 500

// Error is a failed run.
type Error struct {
	Kind Kind
	Code int    // the exit code of the run
	Line string // the first "Error:" line of stderr, without the prefix
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s; proton said: %s", e.what(), e.Line)
}

// what is the part of the message that depends on the kind and the code. The
// exit codes are those of proton-cli (docs/using/output.md).
func (e *Error) what() string {
	switch e.Kind {
	case Auth:
		return "proton is not signed in or the session has expired (exit 2); sign in again with `proton account login`"
	case NotFound:
		return "proton found no such message, attachment, folder or label (exit 3)"
	case Network:
		return "proton could not reach the server, or the server refused the request or limited it (exit 5)"
	case EmptyOutput:
		return "proton exited 0 but printed nothing"
	case BadOutput:
		return "proton exited 0 but its output is not JSON"
	}
	return fmt.Sprintf("proton failed with exit code %d (%s)", e.Code, codeName(e.Code))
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
				return capLine(msg)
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
	return capLine(first)
}

func capLine(s string) string {
	if r := []rune(s); len(r) > maxLine {
		return string(r[:maxLine])
	}
	return s
}
