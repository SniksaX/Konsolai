package redact

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type rule struct {
	name string
	re   *regexp.Regexp
	repl string
}

var rules []rule

func init() {
	rules = []rule{
		{
			name: "pem",
			re:   regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`),
			repl: "[REDACTED:pem]",
		},
		{
			name: "aws",
			re:   regexp.MustCompile(`(?:AKIA|ASIA)[A-Z0-9]{16}`),
			repl: "[REDACTED:aws]",
		},
		{
			name: "github",
			re:   regexp.MustCompile(`(?:ghp|gho|ghu|ghs)_[A-Za-z0-9_]{20,}|github_pat_[A-Za-z0-9_]{20,}`),
			repl: "[REDACTED:github]",
		},
		{
			name: "slack",
			re:   regexp.MustCompile(`xox[abprs]-[A-Za-z0-9-]{10,}`),
			repl: "[REDACTED:slack]",
		},
		{
			name: "sk",
			re:   regexp.MustCompile(`sk-[A-Za-z0-9]{20,}`),
			repl: "[REDACTED:sk]",
		},
		{
			name: "jwt",
			re:   regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`),
			repl: "[REDACTED:jwt]",
		},
		{
			name: "bearer",
			re:   regexp.MustCompile(`(?i)Bearer [A-Za-z0-9._\-+/=]+`),
			repl: "[REDACTED:bearer]",
		},
		{
			name: "urlpass",
			re:   regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^:/?#\s]+):([^@/\s]+)@`),
			repl: "${1}:[REDACTED:urlpass]@",
		},
		{
			name: "kv",
			re:   regexp.MustCompile(`(?i)((?:[A-Za-z0-9_.-]*(?:KEYS?|TOKENS?|SECRETS?|PASSWORDS?|PASSWDS?|PASS|CREDENTIALS?|PRIVATE)[A-Za-z0-9_.-]*|auth(?:orization)?)(?:\s*=\s*|\s*:\s+))("[^"\n]*"|'[^'\n]*'|[^\s"',;)}\]]+)`),
			repl: "${1}[REDACTED:kv]",
		},
		{
			name: "env",
			re:   regexp.MustCompile(`(?m)^(\s*[A-Za-z_][A-Za-z0-9_]*\s*[=:]\s*)([A-Fa-f0-9]{32,}|[A-Za-z0-9_-]{32,})\s*$`),
			repl: "${1}[REDACTED:env]",
		},
	}
}

// kvMarker reports whether one kv prefix is a bare status marker rather than
// a credential key: `go test -v` prints "--- PASS: TestHealth", where PASS
// followed by a colon is a result word. The assignment form (PASS=…) stays a
// credential-shaped key and is still redacted.
func kvMarker(prefix string) bool {
	p := strings.TrimSpace(prefix)
	if !strings.HasSuffix(p, ":") {
		return false
	}
	switch strings.ToUpper(strings.TrimSpace(strings.TrimSuffix(p, ":"))) {
	case "PASS", "FAIL", "SKIP":
		return true
	}
	return false
}

// kvSecretPrefixes are token prefixes that mark a value as a secret even when
// the rest is letters only.
var kvSecretPrefixes = []string{"sk_live_", "sk_test_", "rk_live_", "rk_test_", "pk_live_", "whsec_", "sk-", "ghp_", "gho_", "xox"}

// kvMinSecret is the shortest value the kv rule treats as a secret.
const kvMinSecret = 6

// secretLookingValue reports whether the value after a credential-shaped key
// looks like a secret and not like source code. Code assigns calls
// (getKey()), compares (a == b), names other identifiers or paths
// (config.Token, process.env.API_KEY) and types; a secret is a literal of some
// length with digits or symbols in it. Known secret prefixes have their own
// rules and never reach this test as plain code.
func secretLookingValue(raw string) bool {
	v := strings.Trim(raw, "\"'`,;")
	if len(v) < kvMinSecret {
		return false
	}
	// A comparison or arrow: the value starts with the rest of the operator.
	if v[0] == '=' || v[0] == '>' || v[0] == '<' {
		return false
	}
	// A call, an index, a block or a composite literal.
	if strings.ContainsAny(v, "(){}") || strings.HasPrefix(v, "[") {
		return false
	}
	if strings.Contains(v, "::") || strings.Contains(v, "->") || strings.Contains(v, "${") {
		return false
	}
	// A vendor prefix is a secret whatever follows it.
	for _, prefix := range kvSecretPrefixes {
		if strings.HasPrefix(v, prefix) {
			return true
		}
	}
	// A plain identifier or dotted path (letters, underscores, dots): a name,
	// not a literal.
	letters := true
	digitOrSymbol := false
	for _, r := range v {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_', r == '.':
		case r >= '0' && r <= '9':
			letters = false
			digitOrSymbol = true
		default:
			letters = false
			digitOrSymbol = true
		}
	}
	if letters {
		return false
	}
	return digitOrSymbol
}

func String(s string) string {
	for _, r := range rules {
		if r.name == "kv" {
			s = r.re.ReplaceAllStringFunc(s, func(m string) string {
				sub := r.re.FindStringSubmatch(m)
				if len(sub) == 3 && (kvMarker(sub[1]) || strings.HasPrefix(sub[2], "[REDACTED:") || !secretLookingValue(sub[2])) {
					return m
				}
				return r.re.ReplaceAllString(m, r.repl)
			})
			continue
		}
		s = r.re.ReplaceAllString(s, r.repl)
	}
	return s
}

// Arguments masks a tool call's argument string. Valid JSON is masked value by
// value and stays valid JSON; anything else (a cut or garbled string) is masked
// as text, so it is never left unmasked and never turned into a different valid
// document.
func Arguments(args string) string {
	if json.Valid([]byte(args)) {
		return string(JSON([]byte(args)))
	}
	return String(args)
}

func JSON(raw []byte) []byte {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return raw
	}
	switch raw[0] {
	case '{':
		return redactObject(raw)
	case '[':
		return redactArray(raw)
	case '"':
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return raw
		}
		out, err := json.Marshal(String(s))
		if err != nil {
			return raw
		}
		return out
	default:
		return raw
	}
}

func redactObject(raw []byte) []byte {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return raw
	}
	for k, v := range obj {
		obj[k] = json.RawMessage(JSON(v))
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return b
}

func redactArray(raw []byte) []byte {
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err != nil {
		return raw
	}
	for i, v := range arr {
		arr[i] = json.RawMessage(JSON(v))
	}
	b, err := json.Marshal(arr)
	if err != nil {
		return raw
	}
	return b
}

var envAssign = regexp.MustCompile(`^(\s*(?:export\s+)?[A-Za-z_][A-Za-z0-9_]*\s*[=:]\s*)(\S+)(.*)$`)

func MaskValues(s string) (string, int) {
	if s == "" {
		return s, 0
	}
	lines := strings.Split(s, "\n")
	n := 0
	for i, line := range lines {
		sub := envAssign.FindStringSubmatch(line)
		if sub == nil || sub[2] == "" {
			continue
		}
		n++
		masked := maskKeep4(sub[2])
		// A value may be several tokens ("Bearer <key>", "correct horse").
		// Masking only the first token leaves the rest of the value in the
		// clear, so the whole remainder of the assignment goes too.
		if rest := strings.TrimSpace(sub[3]); rest != "" {
			masked += "…[masked " + strconv.Itoa(len(rest)) + " chars]"
		}
		lines[i] = sub[1] + masked
	}
	return strings.Join(lines, "\n"), n
}

func maskKeep4(v string) string {
	keep := v
	if len(v) > 4 {
		keep = v[:4]
	}
	return keep + "…[masked " + strconv.Itoa(len(v)) + " chars]"
}

func SensitivePath(path string) bool {
	base := filepath.Base(path)
	switch {
	case base == ".env" || strings.HasPrefix(base, ".env."):
		return true
	case strings.HasSuffix(base, ".pem"), strings.HasSuffix(base, ".key"), strings.HasSuffix(base, ".p12"):
		return true
	case strings.HasPrefix(base, "id_rsa"), strings.HasPrefix(base, "id_ed25519"):
		return true
	case base == ".netrc", base == ".pgpass":
		return true
	case strings.HasPrefix(base, "credentials") && strings.HasSuffix(base, ".json"):
		return true
	default:
		return false
	}
}
