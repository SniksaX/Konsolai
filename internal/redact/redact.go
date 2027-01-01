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
			// A token in place of the user has no colon behind it.
			name: "urluser",
			re:   regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[A-Za-z0-9_.%~-]{20,}@`),
			repl: "${1}[REDACTED:urluser]@",
		},
		{
			name: "authheader",
			re:   regexp.MustCompile(`(?i)(authorization:\s*(?:basic|token)\s+)[A-Za-z0-9+/=._-]{8,}`),
			repl: "${1}[REDACTED:authheader]",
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
	case "PASS", "PASSED", "PASSING", "FAIL", "FAILED", "FAILING", "SKIP", "SKIPPED":
		// Test-runner status words ("last check passed: python3 …") are prose,
		// not a PASS credential key; without this the kv rule masks the command
		// that follows the status word.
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

// keyNameParts are the secret key names, matched against one part of a key
// split on _, - and . (DB_PASSWORD, x-api-key, my.service.password).
var keyNameParts = map[string]bool{
	"password": true, "passwd": true, "pwd": true, "secret": true, "token": true,
	"apikey": true, "auth": true,
}

// keyNamePairs are the two-part secret key names (api_key, private_key);
// client_secret, access_token and refresh_token match by their last part.
var keyNamePairs = map[string]bool{"api_key": true, "private_key": true}

// SecretKeyName reports whether a key names a secret: password, passwd, pwd,
// secret, client_secret, token, access_token, refresh_token, api_key, apikey,
// private_key or auth, in any case, alone or as one part of a longer key. A
// camelCase word such as tokenCount or sessionKey is one part and does not
// match; apiKey does.
func SecretKeyName(key string) bool {
	key = strings.ToLower(strings.Trim(key, "\"'`"))
	if key == "" {
		return false
	}
	parts := strings.FieldsFunc(key, func(r rune) bool { return r == '_' || r == '-' || r == '.' })
	for i, p := range parts {
		if keyNameParts[p] {
			return true
		}
		if i > 0 && keyNamePairs[parts[i-1]+"_"+p] {
			return true
		}
	}
	return false
}

// Last words of a name that says where the secret is or how long it counts, not
// what it is: DB_PASSWORD_FILE, SSH_AUTH_SOCK, ACCESS_TOKEN_EXPIRE_MINUTES.
var (
	placeWords = map[string]bool{"file": true, "path": true, "dir": true, "sock": true}
	timeWords  = map[string]bool{"ttl": true, "expire": true, "expires": true, "expiry": true, "expiration": true, "timeout": true,
		"seconds": true, "minutes": true, "hours": true, "days": true}
)

var (
	absolutePath = regexp.MustCompile(`^(?:/|~?/[^/\s].*)$`)
	shortNumber  = regexp.MustCompile(`^[0-9]{1,9}$`)
)

// NotSecret reports a value that is no secret although its name has the word of
// one: the folder of the shell in PWD and OLDPWD, a path under a name that says
// so, or a time under a name that says so. The value has to fit as well: any
// other value under such a name counts as a secret, and so does DB_PWD.
func NotSecret(name, value string) bool {
	name, value = strings.Trim(name, "\"'`"), strings.TrimSpace(strings.Trim(value, "\"'`"))
	if name == "PWD" || name == "OLDPWD" {
		return absolutePath.MatchString(value)
	}
	cut := strings.LastIndexAny(name, "_-.")
	if cut < 0 {
		return false
	}
	last := strings.ToLower(name[cut+1:])
	return placeWords[last] && absolutePath.MatchString(value) || timeWords[last] && shortNumber.MatchString(value)
}

// keyNameRe finds `key = value` and `key: value` with an optionally quoted key.
// The value is a quoted string or one bare token; the caller decides whether
// it is a literal.
var keyNameRe = regexp.MustCompile(`(["']?)([A-Za-z0-9_.-]*[A-Za-z0-9])(["']?)(\s*)([=:])(\s*)("[^"\n]*"|'[^'\n]*'|[^\s"',;(){}\[\]]+)`)

// dottedReference is an identifier path such as req.Token or cfg.Secret.
var dottedReference = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)+$`)

// maskKeyNames masks the literal value after a secret key name, whatever its
// shape. A call (getPassword()), an identifier path (req.Token), a comparison
// (==, =>) or a Go := assignment is left alone.
func maskKeyNames(s string) string {
	locs := keyNameRe.FindAllStringSubmatchIndex(s, -1)
	if len(locs) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	for _, loc := range locs {
		start, end := loc[0], loc[1]
		key := s[loc[4]:loc[5]]
		op := s[loc[10]:loc[11]]
		value := s[loc[14]:loc[15]]
		// The key must start at a word boundary.
		if start > 0 {
			if c := s[start-1]; c == '_' || c == '-' || c == '.' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
				continue
			}
		}
		if !SecretKeyName(key) || NotSecret(key, value) || strings.HasPrefix(strings.Trim(value, "\"'"), "[REDACTED") {
			continue
		}
		if op == ":" && start > 0 && s[start-1] == ':' {
			continue
		}
		if op == "=" && start > 0 && strings.ContainsRune("!<>=:", rune(s[loc[6]-1])) && loc[6] == loc[8] {
			continue
		}
		quoted := value[0] == '"' || value[0] == '\''
		if !quoted {
			first := value[0]
			if (op == "=" && (first == '=' || first == '>')) || (op == ":" && (first == '=' || first == ':')) {
				continue
			}
			if end < len(s) && s[end] == '(' {
				continue
			}
			if dottedReference.MatchString(value) {
				continue
			}
			if loc[2] == loc[3] && loc[6] == loc[7] && signInText(s, loc[4], loc[14], loc[15]) {
				continue
			}
			// An empty value keyword is not a secret.
			switch strings.ToLower(value) {
			case "nil", "null", "none", "undefined":
				continue
			}
		}
		masked := "[REDACTED:kv]"
		if quoted {
			masked = value[:1] + masked + value[:1]
		}
		b.WriteString(s[last:loc[14]])
		b.WriteString(masked)
		last = end
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// Ways to sign in, for signInText. A way says enough alone, a word only in a
// sentence. The lists are short on purpose: a password can be a normal word, so
// a word that is not here still counts as one.
var (
	signInWays = map[string]bool{"jwt": true, "oauth": true, "oauth2": true, "sso": true, "saml": true, "oidc": true, "openid": true,
		"passkey": true, "passkeys": true, "passwordless": true, "nextauth": true, "webauthn": true}
	signInWords = map[string]bool{"email": true, "mail": true, "password": true, "passwords": true, "username": true, "user": true, "users": true,
		"session": true, "sessions": true, "cookie": true, "cookies": true, "token": true, "tokens": true, "magic": true, "link": true, "links": true,
		"login": true, "signin": true, "sign": true, "account": true, "accounts": true, "social": true, "provider": true, "custom": true, "own": true, "simple": true,
		"basic": true, "local": true, "based": true, "google": true, "github": true, "gitlab": true, "microsoft": true, "apple": true, "supabase": true, "firebase": true,
		"clerk": true, "keycloak": true, "we": true, "the": true, "a": true, "an": true, "with": true, "via": true, "by": true, "using": true, "uses": true, "use": true,
		"only": true, "no": true, "not": true, "required": true, "optional": true, "handled": true, "done": true, "and": true, "or": true,
		"avec": true, "par": true, "sans": true, "le": true, "la": true, "une": true, "un": true, "mot": true, "connexion": true}
	// moreWords is the rest of a line that goes on with a word of a sentence.
	moreWords = regexp.MustCompile(`^,?[ \t]+[A-Za-z][A-Za-z/-]*(?:[ \t,.;:]|$)`)
)

// signInText reports that the bare value at s[from:to] is a word of a sentence
// about signing in and no secret, such as "Auth: custom email/password with
// sessions". It is so for the name auth alone, written with a colon, when every
// part of the value is in the lists above, and a word goes on with the sentence
// or the value is the name of a way to sign in. name is where auth starts.
func signInText(s string, name, from, to int) bool {
	key, colon := strings.CutSuffix(strings.TrimSpace(s[name:from]), ":")
	if !colon || !strings.EqualFold(key, "auth") {
		return false
	}
	if name > 0 {
		if c := s[name-1]; c != ' ' && c != '\t' && c != '\n' && c != '*' && c != '(' {
			return false // a part of a longer name, or a quoted one
		}
	}
	value := strings.ToLower(strings.TrimRight(s[from:to], ".*"))
	if strings.Trim(value, "-") == "" {
		return true // the stars of a bold name, or the dash of a list below it
	}
	if value == "email/password" || value == "magic-link" || signInWays[value] {
		return true
	}
	for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == '/' || r == '-' }) {
		if !signInWays[part] && !signInWords[part] {
			return false
		}
	}
	line, _, _ := strings.Cut(s[to:], "\n")
	return moreWords.MatchString(line)
}

// maskPairs masks the value of the kv rule where it looks like a secret.
func maskPairs(s string, r rule) string {
	var b strings.Builder
	last := 0
	for _, loc := range r.re.FindAllStringSubmatchIndex(s, -1) {
		prefix, value := s[loc[2]:loc[3]], s[loc[4]:loc[5]]
		if kvMarker(prefix) || NotSecret(strings.TrimRight(prefix, "=: \t"), value) || strings.HasPrefix(value, "[REDACTED:") || !secretLookingValue(value) ||
			signInText(s, loc[2], loc[4], loc[5]) {
			continue
		}
		b.WriteString(s[last:loc[3]])
		b.WriteString("[REDACTED:" + r.name + "]")
		last = loc[1]
	}
	return b.String() + s[last:]
}

func String(s string) string {
	for _, r := range rules {
		if r.name == "kv" {
			// Secret key names first: their literal values go whatever the
			// shape. A value an earlier shape rule already masked is kept.
			s = maskPairs(maskKeyNames(s), r)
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
		masked := JSON(v)
		if SecretKeyName(k) && jsonLiteral(v) && !wholeMarker(masked) && !NotSecret(k, string(v)) {
			masked = []byte(`"[REDACTED:kv]"`)
		}
		obj[k] = json.RawMessage(masked)
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return b
}

// jsonLiteral reports a JSON string, number or boolean (not null, an object or
// an array).
func jsonLiteral(v json.RawMessage) bool {
	v = bytes.TrimSpace(v)
	if len(v) == 0 {
		return false
	}
	switch v[0] {
	case '{', '[', 'n':
		return false
	}
	return true
}

// wholeMarker reports a JSON string that is one redaction marker, such as
// "[REDACTED:sk]": a shape rule already masked the whole value.
func wholeMarker(v []byte) bool {
	var str string
	if json.Unmarshal(v, &str) != nil {
		return false
	}
	return strings.HasPrefix(str, "[REDACTED:") && strings.HasSuffix(str, "]") && !strings.ContainsAny(str, " \n")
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
