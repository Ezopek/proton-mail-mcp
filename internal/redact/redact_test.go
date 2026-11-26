package redact_test

import (
	"strings"
	"testing"

	"github.com/Ezopek/proton-mail-mcp/internal/redact"
)

// Every secret below is made up; no real account produced it.
func TestStringMasksSecretShapes(t *testing.T) {
	cases := map[string]struct{ in, secret string }{
		"JSON session token": {`{"session_token":"sk-0123456789abcdef"}`, "sk-0123456789abcdef"}, // gitleaks:allow (made-up value, the input of a redaction test)
		"password pair":      {`login password=hunter2hunter2 now`, "hunter2hunter2"},
		"bearer header":      {`Authorization: Bearer abcDEF123456xyz`, "abcDEF123456xyz"},
		"bearer in text":     {`sent bearer abcDEF123456xyz to it`, "abcDEF123456xyz"},
		"JWT":                {`eyJhbGciOi.eyJzdWIiOiIx.c2lnbmF0dXJl`, "eyJhbGciOi"},
		"prefixed key":       {`key sk-ABCDEFGHIJKLMNOP1234 used`, "sk-ABCDEFGHIJKLMNOP1234"},
		"cookie":             {`Cookie: AUTH-abcdef0123456789=value123`, "value123"},
		"session header":     {`x-pm-uid: abcdef0123456789`, "abcdef0123456789"},
		"share link":         {`see https://mail.proton.me/share/abcdef#Secret99 now`, "Secret99"},
		"long opaque run":    {`id=Xq3AbC9dEf1Gh2Ij4Kl5Mn6Op7Qr8St9Uv`, "Xq3AbC9dEf1Gh2Ij4Kl5Mn6Op7Qr8St9Uv"},
		"secret in a query":  {`GET https://example.test/x?token=abc123def456 ok`, "abc123def456"}, // gitleaks:allow (made-up value, the input of a redaction test)
	}
	for name, c := range cases {
		out := redact.String(c.in)
		if strings.Contains(out, c.secret) {
			t.Errorf("%s: %q still holds the secret: %q", name, c.in, out)
		}
		if again := redact.String(out); again != out {
			t.Errorf("%s: not idempotent: %q then %q", name, out, again)
		}
	}
}

func TestStringLeavesOrdinaryTextAlone(t *testing.T) {
	for _, s := range []string{
		"", "Error: message not found", "see https://example.test/docs for help",
		"sha256 " + strings.Repeat("ab", 32), "550e8400-e29b-41d4-a716-446655440000", "count=3",
	} {
		if got := redact.String(s); got != s {
			t.Errorf("%q was changed to %q", s, got)
		}
	}
}

func TestWithoutLongRunsKeepsTheLongRunGuess(t *testing.T) {
	run := "Xq3AbC9dEf1Gh2Ij4Kl5Mn6Op7Qr8St9Uv"
	if got := redact.WithoutLongRuns(run); got != run {
		t.Errorf("a bare run is only a guess, got %q", got)
	}
	if got := redact.WithoutLongRuns(`{"password":"x"}`); got == `{"password":"x"}` {
		t.Error("a secret key must still be masked")
	}
}
