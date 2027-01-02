package agent

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// The question about files that no diff can show says in a plain word what they
// are. The content decides, not the name.
func TestOwnQuestionNamesTheKind(t *testing.T) {
	one := func(path, content string) ownYes {
		return ownYes{path: path, why: "it is not text, so no diff can show the change", held: &sandbox.Held{Path: path, After: []byte(content), Diff: "(not text: 0 -> 9 bytes)"}}
	}
	font, picture := "wOF2\x00\x01\x00\x00", "\x89PNG\r\n\x1a\n\x00"
	for name, c := range map[string]struct {
		list []ownYes
		want string
	}{
		"fonts":    {[]ownYes{one("a.woff2", font), one("b.woff2", font)}, "Which of these 2 fonts do you want to keep? They give a page or an app its letters. They are not text, so the changes cannot show what is in them. Later."},
		"pictures": {[]ownYes{one("a.png", picture), one("b.png", picture)}, "Which of these 2 pictures do you want to keep? "},
		"mixed":    {[]ownYes{one("a.woff2", font), one("b.png", picture)}, "Which of these 2 do you want to keep? Later."},
		"a lie":    {[]ownYes{one("a.woff2", font), one("b.woff2", "\x7fELF\x02\x01\x01")}, "Which of these 2 do you want to keep? Later."},
		"a folder": {[]ownYes{one("a.woff2", font), {path: "x/", why: "other"}}, "Which of these 2 do you want to keep? Later."},
	} {
		if q, groups := ownQuestion(c.list, "Later."); !strings.HasPrefix(q.Title, c.want) || len(groups) != 2 || len(q.Options) != 2 {
			t.Errorf("%s: %q with %q", name, q.Title, q.Options)
		}
	}
}
