package redact

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestKVRuleLeavesOrdinaryCodeAlone: source lines that name a key, token or
// password but assign a call, a comparison, a type or another identifier are
// not secrets and stay as written.
func TestKVRuleLeavesOrdinaryCodeAlone(t *testing.T) {
	for _, line := range []string{
		"const currentKey = getKey()",
		"if tokenA == tokenB {",
		"if (token === other) return",
		`apiKey := os.Getenv("API_KEY")`,
		"const apiKey = process.env.API_KEY;",
		"var secretName string = lookup(name)",
		"token = config.Token",
		"password: passwordField,",
		"secret = nil",
		"keys = []string{}",
		"key: string",
		"authorization: headers.Authorization,",
		"cache_key = make_key(user, scope)",
		"lastToken => nextToken",
	} {
		if got := String(line); got != line {
			t.Errorf("code was masked:\n  in:  %s\n  out: %s", line, got)
		}
	}
}

// TestKVRuleStillMasksSecretLookingValues: a credential-shaped key with a value
// that looks like a secret (long enough, with digits or symbols, or a known
// prefix) is masked.
func TestKVRuleStillMasksSecretLookingValues(t *testing.T) {
	for _, tc := range []struct{ in, secret string }{
		{"api_key=Zq8vL2xTn4RkB7wY", "Zq8vL2xTn4RkB7wY"},
		{`password = "Tr0ub4dor&3xyz"`, "Tr0ub4dor&3xyz"},
		{"STRIPE_SECRET=rk_live_51Habc123def456", "rk_live_51Habc123def456"},
		{"token: 9f86d081884c7d659a2feaa0c55ad015", "9f86d081884c7d659a2feaa0c55ad015"},
		{"DB_PASSWORD=pa55w0rd-2026!", "pa55w0rd-2026!"},
		{"auth: ghp_" + strings.Repeat("a1", 15), strings.Repeat("a1", 15)},
	} {
		got := String(tc.in)
		if strings.Contains(got, tc.secret) {
			t.Errorf("secret leaked:\n  in:  %s\n  out: %s", tc.in, got)
		}
		if !strings.Contains(got, "[REDACTED") {
			t.Errorf("no mask in %q", got)
		}
	}
}

// TestKVRuleMasksOnlyTheValueInsideJSONText: a secret after a key inside text
// that is itself JSON is masked without eating the quote, comma or brace that
// follows it, so the text still parses.
func TestKVRuleMasksOnlyTheValueInsideJSONText(t *testing.T) {
	secret := "Zq8vL2xTn4RkB7wY"
	for _, in := range []string{
		`{"note": "password: ` + secret + `", "x": 1}`,
		`{"note":"token=` + secret + `","list":["a","b"]}`,
		`{"a": {"b": "api_key=` + secret + `"}}`,
	} {
		got := String(in)
		if strings.Contains(got, secret) {
			t.Errorf("the secret survived: %s", got)
		}
		if !json.Valid([]byte(got)) {
			t.Errorf("masking broke the JSON:\n  in:  %s\n  out: %s", in, got)
		}
	}
}

// TestArgumentsMaskedAsJSONWhenValidAndAsTextWhenNot: valid argument JSON stays
// valid with the secret masked; a cut string is masked as text.
func TestArgumentsMaskedAsJSONWhenValidAndAsTextWhenNot(t *testing.T) {
	secret := "Zq8vL2xTn4RkB7wY"
	valid := Arguments(`{"note": "password: ` + secret + `", "x": 1}`)
	if !json.Valid([]byte(valid)) || strings.Contains(valid, secret) {
		t.Errorf("valid arguments: %s", valid)
	}
	cut := Arguments(`{"note": "password: ` + secret)
	if strings.Contains(cut, secret) {
		t.Errorf("a cut argument string kept the secret: %s", cut)
	}
}
