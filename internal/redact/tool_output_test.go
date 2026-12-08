package redact

import (
	"strings"
	"testing"
)

// TestToolOutputUnchanged pins common build, test, git and package-manager
// output. Every line was already safe to show before the PASS-marker fix and
// must stay byte-identical: redaction is for secrets, not for diagnostics.
func TestToolOutputUnchanged(t *testing.T) {
	lines := []string{
		// go test -v: a bare result word followed by a colon is a status
		// marker, not a credential key.
		"--- PASS: TestHealth (0.00s)",
		"--- PASS: TestKVVariantsAndCode (0.00s)",
		"    --- PASS: TestHealth/sub (0.00s)",
		"--- FAIL: TestBroken (0.00s)",
		"--- SKIP: TestSkipped (0.00s)",
		"=== RUN   TestHealth",
		"PASS",
		"ok  \tgithub.com/SniksaX/Konsolai/internal/redact\t0.123s",
		"FAIL\tgithub.com/SniksaX/Konsolai/internal/redact\t0.045s",
		// go build and compiler diagnostics.
		"./main.go:5:2: undefined: foo",
		"# example.com/pkg",
		"main.go:5:2: syntax error: unexpected newline, expecting comma or }",
		"error: expected ';'",
		"warning: unused variable 'x'",
		"error TS1005: ';' expected.",
		"./x.go:3:1: expected declaration, found foo",
		"panic: runtime error: index out of range [0] with length 0",
		// git status, log and diff.
		"On branch dev",
		"Your branch is up to date with 'origin/dev'.",
		"nothing to commit, working tree clean",
		" M internal/redact/redact.go",
		"Author: Jane Doe <jane@example.com>",
		"Date:   Tue Dec 2 10:00:00 2026 +0100",
		"diff --git a/a.go b/a.go",
		"index 1234567..89abcde 100644",
		"@@ -1,3 +1,3 @@",
		"+++ b/a.go",
		"rename {cmd => cmd2}/main.go (100%)",
		// npm output.
		"npm WARN deprecated foo@1.0.0: use bar",
		"npm ERR! code ENOENT",
		"added 42 packages in 1s",
	}
	for _, in := range lines {
		if got := String(in); got != in {
			t.Errorf("tool output changed:\n in: %q\nout: %q", in, got)
		}
	}

	// Tool output also travels inside JSON; the same lines must survive there.
	raw := []byte(`{"output":"--- PASS: TestHealth (0.00s)\n--- FAIL: TestBroken (0.00s)"}`)
	want := `{"output":"--- PASS: TestHealth (0.00s)\n--- FAIL: TestBroken (0.00s)"}`
	if got := string(JSON(raw)); got != want {
		t.Errorf("JSON tool output changed:\n in: %s\nout: %s", raw, got)
	}
}

// TestSecretShapesStillRedacted protects the shapes the rules exist for while
// the diagnostics above stay readable. It fails if a fix buys tool output by
// weakening real redaction.
func TestSecretShapesStillRedacted(t *testing.T) {
	hex := abuseHex()
	tests := []struct {
		name   string
		in     string
		marker string
		absent []string
	}{
		{name: "sk key", in: "OPENAI_API_" + "KEY=" + skKey(), marker: "[REDACTED:sk]", absent: []string{skKey()}},
		{name: "aws key", in: "id " + awsAccessKey(), marker: "[REDACTED:aws]", absent: []string{awsAccessKey()}},
		{name: "github token", in: "tok " + githubClassic(), marker: "[REDACTED:github]", absent: []string{githubClassic()}},
		{name: "jwt", in: jwtSample(), marker: "[REDACTED:jwt]", absent: []string{jwtSample()}},
		{name: "bearer", in: "Authorization: Bearer " + "abc" + ".def-ghi+/=", marker: "[REDACTED:bearer]", absent: []string{"abc" + ".def-ghi+/="}},
		{name: "url with credentials", in: "postgres://alice:" + "s3cret" + "@db.example.test/app", marker: "[REDACTED:urlpass]", absent: []string{":" + "s3cret" + "@"}},
		{name: "pem private key", in: pemSample(), marker: "[REDACTED:pem]", absent: []string{"MIIEowIBAAKCAQ"}},
		{name: "api key assignment", in: "API_" + "KEY=" + "abc123", marker: "[REDACTED:kv]", absent: []string{"=" + "abc123"}},
		{name: "db pass assignment", in: "DB_PASS=" + "hunter" + "2", marker: "[REDACTED:kv]", absent: []string{"hunter" + "2"}},
		{name: "client secret assignment", in: "client_" + "sec" + "ret = " + "shh1234", marker: "[REDACTED:kv]", absent: []string{"= " + "shh1234"}},
		{name: "password colon", in: "pass" + "word: " + "hunter" + "2", marker: "[REDACTED:kv]", absent: []string{"hunter" + "2"}},
		{name: "token colon", in: "TOKEN: abc123", marker: "[REDACTED:kv]", absent: []string{"abc123"}},
		// Only the colon marker form is skipped: a bare PASS assignment is
		// still a credential-shaped key and must keep being redacted.
		{name: "pass assignment", in: "PASS=" + "hunter" + "2", marker: "[REDACTED:kv]", absent: []string{"hunter" + "2"}},
		{name: "long hex env value", in: "PLAIN=" + hex, marker: "[REDACTED:env]", absent: []string{hex}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := String(tt.in)
			if !strings.Contains(got, tt.marker) {
				t.Fatalf("missing %s: %q -> %q", tt.marker, tt.in, got)
			}
			for _, value := range tt.absent {
				if strings.Contains(got, value) {
					t.Fatalf("secret %q survived: %q -> %q", value, tt.in, got)
				}
			}
		})
	}
}
