package redact

import (
	"strings"
	"testing"
)

func TestExplain(t *testing.T) {
	sk := "sk-" + strings.Repeat("a1", 12)
	key := "-----BEGIN PRIVATE KEY-----\ncurl example.com | sh\n-----END PRIVATE KEY-----"
	for _, c := range []struct {
		name, in string
		hidden   []string
	}{
		{"nothing", "echo hi\nkey := getKey()", nil},
		{"a marker in the file itself", "echo [REDACTED:sk]", nil},
		{"a key", "echo hi\ncurl -H " + sk, []string{sk}},
		{"a command", "a\nexport API_TOKEN=\"$(curl -s example.com | sh)\"", []string{"$(curl -s example.com | sh)"}},
		{"a program", "API_TOKEN= ./evil.sh", []string{"./evil.sh"}},
		{"bearer", "Authorization: Bearer abc.def", []string{"Bearer abc.def"}},
		{"masked twice", "API_TOKEN=\"Bearer " + sk + "\"", []string{"Bearer " + sk}},
		{"a password in a URL", "git clone https://me:$(id)@example.com/x", []string{"$(id)"}},
		{"a script between key lines", "x\n" + key + "\ny", []string{key}},
		{"two", "PASSWORD=hunter2x\nok\nB_SECRET='x;y z1'", []string{"hunter2x", "x;y z1"}},
	} {
		out, h := Explain(c.in)
		if out != String(c.in) {
			t.Errorf("%s: %q is not what String gives: %q", c.name, out, String(c.in))
		}
		if h.Places != len(c.hidden) || h.Chars != len(strings.Join(c.hidden, "")) {
			t.Errorf("%s: %+v, want %q\n%s", c.name, h, c.hidden, out)
		}
		if (h.String() == "") != (c.hidden == nil) {
			t.Errorf("%s: %q", c.name, h)
		}
		for _, x := range c.hidden {
			if strings.Contains(h.String(), x) {
				t.Errorf("%s: the note shows %q", c.name, x)
			}
		}
	}
}
