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

// TestNamesThatOnlySoundSecret: the folder of the shell, a path or a time stays
// readable. The same names with another value, and names that can hold a real
// password, are masked as before.
func TestNamesThatOnlySoundSecret(t *testing.T) {
	for _, in := range []string{
		"PWD=/work/shop", "OLDPWD=/work/other", `PWD="/work/my shop"`, "SSH_AUTH_SOCK=/run/user/1000/agent.sock",
		"DB_PASSWORD_FILE=/run/secrets/db1", "SSH_PRIVATE_KEY_PATH=~/.ssh/id_ed25519", "PASSWORD_STORE_DIR: /work/store1",
		"ACCESS_TOKEN_EXPIRE_MINUTES = 30", "TOKEN_TTL=3600",
	} {
		if got := String(in); got != in {
			t.Errorf("%q became %q", in, got)
		}
	}
	for _, in := range []string{
		"PWD=hunter22", "pwd: 1234", "pwd=/work/shop1", "DB_PWD=/work/shop1", "MYSQL_PWD=/abc1", "OLD_PWD=/work/shop1", "AUTH=/work/a1",
		"DB_PASSWORD_FILE=hunter22", "SSH_AUTH_SOCK=hunter22", "TOKEN_TTL=a1b2c3d4", "TOKEN_DAYS=1234567890123", "SECRET=3600", "API_KEY=/work/a1",
	} {
		if got := String(in); !strings.Contains(got, "[REDACTED") {
			t.Errorf("%q stayed %q", in, got)
		}
	}
	var m map[string]any
	_ = json.Unmarshal(JSON([]byte(`{"PWD":"/work/shop","pwd":"/work/shop","DB_PWD":"x","TOKEN_TTL":3600,"TOKEN_FILE":"hunter22"}`)), &m)
	if m["PWD"] != "/work/shop" || m["TOKEN_TTL"] != float64(3600) {
		t.Errorf("a path or a time was masked: %v", m)
	}
	for _, k := range []string{"pwd", "DB_PWD", "TOKEN_FILE"} {
		if s, _ := m[k].(string); !strings.HasPrefix(s, "[REDACTED") {
			t.Errorf("%s stayed: %v", k, m[k])
		}
	}
}
