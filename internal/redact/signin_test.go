package redact

import (
	"strings"
	"testing"
)

// A sentence about signing in is no secret.
func TestSentenceAfterAuthStays(t *testing.T) {
	for _, in := range []string{
		"Auth: custom email/password with sessions in a cookie.",
		"auth: email and password, no other way",
		"- Auth: email/password",
		"- Auth: email/password.",
		"**Auth:** custom email/password, no provider",
		"Auth: OAuth",
		"AUTH: jwt",
		"auth: google, later github",
		"Auth: session-based login",
		"Auth: magic-link",
		"The app has auth: custom sessions and a cookie",
		"auth:\n  - email/password",
	} {
		if got := String(in); got != in {
			t.Errorf("String(%q) = %q", in, got)
		}
		if got := string(JSON([]byte(`{"text":"` + strings.ReplaceAll(in, "\n", `\n`) + `"}`))); strings.Contains(got, "REDACTED") {
			t.Errorf("JSON(%q) = %s", in, got)
		}
	}
}

// A real value after auth, and every value after another name, is masked as
// before.
func TestValueAfterAuthIsMasked(t *testing.T) {
	for in, secret := range map[string]string{
		"auth: hunter2":                          "hunter2",
		"auth: swordfish":                        "swordfish",
		"Auth: swordfish for the admin page":     "swordfish",
		"auth: admin/letmein":                    "letmein",
		"auth: user/password":                    "user/password",
		"auth: password":                         " password",
		"auth: custom":                           "custom",
		"auth: email/hunter2 for the test user":  "hunter2",
		"auth: token-4f9a1c with it":             "4f9a1c",
		"auth: dXNlcjpwYXNz":                     "dXNlcjpwYXNz",
		"auth: custom\nnext line":                "custom",
		"auth=custom email login":                "custom",
		`auth: "custom email/password"`:          "custom",
		"auth: 'custom' email login":             "custom",
		`"auth": custom email login`:             "custom",
		"DB_AUTH: custom email login":            "custom",
		"db.auth: custom email login":            "custom",
		"x-auth: custom email/password login":    "custom",
		"password: custom email login":           "custom",
		"password: hunter2":                      "hunter2",
		"Password: email/password for the app":   "email/password",
		"token: google login":                    "google",
		"secret: session cookie":                 "session",
		"Auth: custom email, password: hunter2":  "hunter2",
		"Auth: custom email/password, token: s3": "s3",
		"auth: ghp_" + strings.Repeat("a1", 15):  strings.Repeat("a1", 15),
	} {
		got := String(in)
		if strings.Contains(got, secret) || !strings.Contains(got, "[REDACTED:") {
			t.Errorf("String(%q) = %q, still holds %q", in, got, secret)
		}
		if again := String(got); again != got {
			t.Errorf("masked twice: %q, then %q", got, again)
		}
	}
	if got := string(JSON([]byte(`{"auth":"custom email/password with sessions"}`))); strings.Contains(got, "custom") {
		t.Errorf("a JSON value of auth: %s", got)
	}
}
