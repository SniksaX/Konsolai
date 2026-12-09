package redact

import (
	"strings"
	"testing"
)

// TestCheckStatusWordsAreNotCredentialKeys pins the Group 3c/6a bug: the note
// "last check passed: python3 -m pytest (exit 0)" must survive redaction. The
// kv rule used to see the status word "passed:" as a PASS credential key and
// mask the command value that follows it.
func TestCheckStatusWordsAreNotCredentialKeys(t *testing.T) {
	cases := []string{
		"step limit reached (20 steps) · last check passed: python3 -m pytest (exit 0)",
		"last check passed: python3 todo.py add x",
		"last check failed: go1.22 test ./... (exit 1)",
		"check skipped: node18 scripts/check.js",
	}
	for _, in := range cases {
		if got := String(in); got != in {
			t.Fatalf("status note was masked:\n in: %q\nout: %q", in, got)
		}
	}
}

// TestStatusWordFixKeepsSecretsMasked proves the narrow change did not weaken
// real secret redaction: assignment-form PASS=, API keys, bearer tokens, DSN
// passwords, JSON secrets and registered secret shapes stay masked.
func TestStatusWordFixKeepsSecretsMasked(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"PASS=abc123def", "PASS=[REDACTED:kv]"},
		{"api_key=sk_live_abc123456789", "api_key=[REDACTED:kv]"},
		{"Authorization: Bearer abc.def.123", "Authorization: [REDACTED:bearer]"},
		{"postgres://user:hunter2@localhost:5432/db", "postgres://user:[REDACTED:urlpass]@localhost:5432/db"},
		{`{"password": "hunter2"}`, `{"password": "[REDACTED:kv]"}`},
		{"sk-abcdefghijklmnopqrstuvwxyz", "[REDACTED:sk]"},
	}
	for _, tc := range cases {
		got := String(tc.in)
		if got != tc.want {
			t.Fatalf("secret redaction changed:\n in: %q\nout: %q\nwant:%q", tc.in, got, tc.want)
		}
		if strings.Contains(got, "hunter2") || strings.Contains(got, "sk_live_abc") {
			t.Fatalf("secret leaked: %q", got)
		}
	}
}
