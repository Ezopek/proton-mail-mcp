package protonerr

import (
	"errors"
	"strings"
	"testing"
)

const stderrLine = "Error: message not found: 'x'\n"

func asError(t *testing.T, err error) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("want an *Error, got %v", err)
	}
	return e
}

func TestEveryExitCodeIsAnErrorOfItsKindCarryingTheErrorLine(t *testing.T) {
	cases := []struct {
		code int
		kind Kind
		text string // a phrase that tells this code from the others
	}{
		{1, Other, "exit code 1 (invalid use)"},
		{2, Auth, "not signed in"},
		{3, NotFound, "no such message"},
		{4, Other, "exit code 4 (ambiguous reference or conflict)"},
		{5, Network, "could not reach the server"},
		{6, Other, "exit code 6 (refused by the confirmation policy)"},
		{7, Other, "exit code 7 (internal error)"},
		{8, Other, "exit code 8 (unsupported)"},
		{130, Other, "exit code 130 (interrupted)"},
		{9, Unconfirmed, "exit 9"},
		{99, Other, "exit code 99 (unknown code)"},
		{-1, Other, "exit code -1 (unknown code)"},
	}
	seen := map[string]int{}
	for _, c := range cases {
		out, err := Parse(c.code, []byte(`{"messages":[]}`), []byte("noise\n"+stderrLine+"Error: a second line\n"))
		if out != nil {
			t.Errorf("exit %d: a result %q beside an error", c.code, out)
		}
		e := asError(t, err)
		if e.Kind != c.kind || e.Code != c.code {
			t.Errorf("exit %d: kind %q code %d, want %q %d", c.code, e.Kind, e.Code, c.kind, c.code)
		}
		if e.Line != "message not found: 'x'" {
			t.Errorf("exit %d: line %q", c.code, e.Line)
		}
		if !strings.Contains(err.Error(), c.text) || !strings.HasSuffix(err.Error(), "proton said: message not found: 'x'") {
			t.Errorf("exit %d: text %q lacks %q or the proton line", c.code, err.Error(), c.text)
		}
		if prev, dup := seen[err.Error()]; dup {
			t.Errorf("exit %d has the same text as exit %d: %q", c.code, prev, err.Error())
		}
		seen[err.Error()] = c.code
	}
}

func TestTextMapsTheSameCodes(t *testing.T) {
	for _, code := range []int{1, 2, 3, 4, 5, 6, 7, 8, 130, 42} {
		s, err := Text(code, []byte("a body"), []byte(stderrLine))
		_, want := Parse(code, nil, []byte(stderrLine))
		if s != "" || err == nil || err.Error() != want.Error() {
			t.Errorf("exit %d: %q, %v; want the error %v", code, s, err, want)
		}
	}
	for _, body := range []string{"a body\n", ""} {
		got, err := Text(0, []byte(body), []byte(stderrLine))
		if err != nil || got != body {
			t.Errorf("exit 0, body %q: got %q, %v", body, got, err)
		}
	}
}

func TestExitZeroWithoutUsableOutputIsAnError(t *testing.T) {
	cases := []struct {
		name   string
		stdout string
		kind   Kind
		text   string
	}{
		{"empty", "", EmptyOutput, "printed nothing"},
		{"blank", " \n\t\n", EmptyOutput, "printed nothing"},
		{"plain text", "created", BadOutput, "not JSON"},
		{"truncated object", `{"messages": [`, BadOutput, "not JSON"},
		{"a scalar", `42`, BadOutput, "not JSON"},
		{"null", `null`, BadOutput, "not JSON"},
		{"a string", `"x"`, BadOutput, "not JSON"},
	}
	for _, c := range cases {
		out, err := Parse(0, []byte(c.stdout), []byte(stderrLine))
		if out != nil {
			t.Errorf("%s: a result %q beside an error", c.name, out)
		}
		e := asError(t, err)
		if e.Kind != c.kind || e.Code != 0 || !strings.Contains(err.Error(), c.text) || e.Line != "message not found: 'x'" {
			t.Errorf("%s: %+v, %q", c.name, e, err)
		}
	}
}

func TestTheFirstJSONValueIsReadAndFurtherOnesAreIgnored(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"one object":            {`{"id":"a"}`, `{"id":"a"}`},
		"leading space":         {" \n{\"id\":\"a\"}\n", `{"id":"a"}`},
		"two objects (F3)":      {`{"id":"a"}` + "\n" + `{"skipped":"change"}`, `{"id":"a"}`},
		"object then garbage":   {`{"id":"a"} not json at all`, `{"id":"a"}`},
		"an array":              {`[{"id":"a"}]`, `[{"id":"a"}]`},
		"array then an object":  {`[1]` + "\n" + `{"x":1}`, `[1]`},
		"nested braces in text": {`{"body":"} {"}`, `{"body":"} {"}`},
	} {
		got, err := Parse(0, []byte(c.in), nil)
		if err != nil || string(got) != c.want {
			t.Errorf("%s: got %q, %v; want %q", name, got, err, c.want)
		}
	}
}

func TestTheErrorLineFallbacks(t *testing.T) {
	cases := []struct{ name, stderr, want string }{
		{"the first Error line wins", "Error: first\nError: second\n", "first"},
		{"it is found after other lines", "hint: x\n\nError: found\n", "found"},
		{"indented", "  Error:   spaced out  \n", "spaced out"},
		{"no Error line: the first non-empty line", "\n\nsomething broke\nmore\n", "something broke"},
		{"an Error prefix with nothing after it is skipped", "Error:\nreal text\n", "real text"},
		{"only an empty Error prefix", "Error:\n", noMessage},
		{"empty stderr", "", noMessage},
		{"blank stderr", " \n \n", noMessage},
		{"the prefix is case sensitive", "error: lower\nError: upper\n", "upper"},
	}
	for _, c := range cases {
		_, err := Parse(1, nil, []byte(c.stderr))
		if got := asError(t, err).Line; got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAnExitZeroWithAnObjectIsNotAnError(t *testing.T) {
	got, err := Parse(0, []byte(`{"count":0,"messages":[]}`), []byte(stderrLine))
	if err != nil || string(got) != `{"count":0,"messages":[]}` {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestAnUnknownSenderIsNotReportedAsAMissingMessage(t *testing.T) {
	_, err := Parse(3, nil, []byte("Error: No address matching \"x@example.test\" can send mail\n"))
	e := asError(t, err)
	if e.Kind != NotFound || e.Code != 3 {
		t.Errorf("kind %q code %d, want not-found 3", e.Kind, e.Code)
	}
	if got := err.Error(); !strings.Contains(got, "refused the sender address") || strings.Contains(got, "no such message") || !strings.HasSuffix(got, "proton said: No address matching \"x@example.test\" can send mail") {
		t.Errorf("text %q", got)
	}
}

// Exit 9 of a change is its own kind: the change may or may not have been made.
// A send that ends with 9 stays an unknown outcome, which names the draft.
func TestExit9IsAChangeThatMayHaveBeenMade(t *testing.T) {
	_, err := ParseResult(9, nil, []byte("Error: no answer\n"), "moved")
	var e *Error
	if !errors.As(err, &e) || e.Kind != Unconfirmed || e.Code != 9 || !strings.Contains(err.Error(), "may or may not have been made") {
		t.Errorf("a change: %v", err)
	}
	for name, send := range map[string]func() error{
		"send":       func() error { _, err := ParseSend(9, nil, nil); return err },
		"draft send": func() error { _, err := ParseSendDraft(9, nil, nil, "d1"); return err },
	} {
		if !errors.As(send(), &e) || e.Kind != OutcomeUnknown {
			t.Errorf("%s: %v", name, send())
		}
	}
}
