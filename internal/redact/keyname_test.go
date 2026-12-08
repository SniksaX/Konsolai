package redact

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestKeyNameRuleMasksLiteralsOfSecretKeys: a value after a secret key name is
// masked whatever its shape, when it is a literal.
func TestKeyNameRuleMasksLiteralsOfSecretKeys(t *testing.T) {
	cases := map[string]string{
		"password=hunter":                 "hunter",
		`DB_PASSWORD="abc"`:               "abc",
		"x-api-key: abc":                  "abc",
		"pwd: 1234":                       "1234",
		"client_secret = 'q'":             "'q'",
		"ACCESS_TOKEN=abc":                "abc",
		"refresh_token: x":                ": x",
		"apiKey: abc":                     "abc",
		"private_key=k":                   "=k",
		"auth: s3":                        "s3",
		`config "secret": "x" end`:        `"x"`,
		"export STRIPE_SECRET=letters":    "letters",
		"Token = 42":                      "42",
		"passwd=hunter more text":         "hunter",
		"my.service.password: hunter2 ok": "hunter2",
	}
	for in, leaked := range cases {
		got := String(in)
		if strings.Contains(got, leaked) {
			t.Errorf("String(%q) = %q, still holds %q", in, got, leaked)
		}
		if !strings.Contains(got, "[REDACTED") {
			t.Errorf("String(%q) = %q, nothing masked", in, got)
		}
	}
}

// TestKeyNameRuleLeavesReferencesAndCallsAlone: an identifier reference, a
// call, a comparison or a := assignment is code, not a literal.
func TestKeyNameRuleLeavesReferencesAndCallsAlone(t *testing.T) {
	for _, in := range []string{
		"const currentKey = getKey()",
		"password = getPassword()",
		"token := req.Token",
		"if token == other {",
		"secret: cfg.Secret,",
		"tokenCount = 0",
		"maxTokens = room",
		"sessionKey: id,",
		"case auth => next",
	} {
		if got := String(in); got != in {
			t.Errorf("String(%q) = %q, want unchanged", in, got)
		}
	}
}

// TestJSONMasksValuesBySecretKeyName: in JSON objects the value of a secret
// key is masked whatever its shape; other keys and nested objects keep theirs,
// and the result stays valid JSON.
func TestJSONMasksValuesBySecretKeyName(t *testing.T) {
	in := `{"secret":"x","DB_PASSWORD":"abc","x-api-key":7,"auth":{"user":"bob","token":"t"},"name":"keep","count":3}`
	out := JSON([]byte(in))
	if !json.Valid(out) {
		t.Fatalf("invalid JSON: %s", out)
	}
	var m map[string]any
	_ = json.Unmarshal(out, &m)
	for _, k := range []string{"secret", "DB_PASSWORD", "x-api-key"} {
		if s, ok := m[k].(string); !ok || !strings.HasPrefix(s, "[REDACTED") {
			t.Errorf("%s = %v, want masked", k, m[k])
		}
	}
	auth, _ := m["auth"].(map[string]any)
	if auth["user"] != "bob" || !strings.HasPrefix(auth["token"].(string), "[REDACTED") {
		t.Errorf("nested auth object %v", auth)
	}
	if m["name"] != "keep" || m["count"] != float64(3) {
		t.Errorf("other keys changed: %v", m)
	}
}
