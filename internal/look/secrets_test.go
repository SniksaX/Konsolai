package look

import (
	"strings"
	"testing"
)

func TestEnvSecrets(t *testing.T) {
	got := map[string]string{}
	for _, s := range EnvSecrets(".env", []byte("# NOTE=comment here\nexport A = 'one value'\nB=\"two # not a comment\" # note\nC=three3 # note\nPORT=3000\nON=true\nE=\nSHORT=abc\nPIN=482913\nKEY=\"first line of it\nsecond line of it\"\n")) {
		if !strings.HasSuffix(s.Name, " from .env") {
			t.Error(s.Name)
		}
		got[s.Value] = s.Name
	}
	for _, v := range []string{"one value", "two # not a comment", "three3", "482913", "first line of it", "second line of it"} {
		if got[v] == "" {
			t.Errorf("%q is missing in %v", v, got)
		}
		delete(got, v)
	}
	if delete(got, "three3 # note"); len(got) > 0 {
		t.Errorf("too much: %v", got)
	}
}

func TestHide(t *testing.T) {
	secrets := []Secret{{"WORD from .env", "test"}, {"LONG from .env", "https://shop.example/a?b=c"}}
	for text, name := range map[string]string{
		"a test here": "WORD", "TEST": "WORD", "the latest news, contest, tests": "", "open https://shop.\nexample/a?b=c now": "LONG", "shop.example": "",
		"password=hunter2hunter2": "looks like a key",
	} {
		r := Report{Views: []View{{Words: text, Title: text, Findings: []Finding{{Kind: "error", Said: text}}}}}
		why := r.Hide(secrets)
		if (why != "") != (name != "") || !strings.Contains(why, name) {
			t.Errorf("%q: %q", text, why)
		}
		if v := r.Views[0]; name != "" && (v.Title != hidden || v.Findings[0].Said != hidden) || name == "" && v.Title != text || v.Words != "" {
			t.Errorf("%q: %+v", text, v)
		}
	}
	unread := Report{Views: []View{{Unread: true}}}
	if why := unread.Hide(nil); !strings.Contains(why, "could not be read") {
		t.Error(why)
	}
	moved := Report{Views: []View{{}, {Moved: true}}}
	if why := moved.Hide(nil); !strings.Contains(why, "did not hold still") {
		t.Error(why)
	}
	gone := Report{Views: []View{{Before: "a test here"}}}
	if why := gone.Hide(secrets); !strings.Contains(why, "WORD") || gone.Views[0].Before != "" {
		t.Error(why)
	}
	if why := (&Report{Views: []View{{}}}).Hide([]Secret{{Name: "a file that could not be read"}}); why == "" {
		t.Error("a file that nobody could read is no reason")
	}
}
