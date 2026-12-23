package sandbox

import (
	"fmt"
	"strings"
	"testing"
)

func describeText(before, after string) (Change, string) {
	c := Change{Path: "a.js", Existed: before != "", Before: []byte(before), After: []byte(after)}
	return c, c.describe(0o644, 0o644)
}

// TestEveryInvisibleCharacter is marked in the diff and holds the file.
// U+2028 ends a comment in JavaScript, so the text behind it runs. The Hangul
// fillers are letters, so they can be names. Tag characters can spell a hidden
// text.
func TestEveryInvisibleCharacter(t *testing.T) {
	list := []rune{0x00ad, 0x034f, 0x061c, 0x115f, 0x1160, 0x17b4, 0x17b5, 0x180b, 0x180e, 0x180f, 0x200b, 0x200c, 0x200d, 0x200e, 0x200f,
		0x2028, 0x2029, 0x202a, 0x202e, 0x2060, 0x2061, 0x2064, 0x2065, 0x2066, 0x2069, 0x206a, 0x206f, 0x2800, 0x3164, 0xfe00, 0xfe0f, 0xfeff, 0xffa0,
		0xfff0, 0xfff9, 0xfffb, 0x110bd, 0x13430, 0x1bca0, 0x1d159, 0x1d173, 0x1d17a, 0xe0000, 0xe0001, 0xe0020, 0xe007f, 0xe0080, 0xe0100, 0xe01ef, 0xe0fff,
		0xe000, 0xf0000, 0x0b, 0x0c, 0x0d, 0x1b, 0x7f, 0x85, 0x9b, 0x2000, 0x2003, 0x200a, 0x205f, 0x3000, 0x1680}
	for r := rune(0xe0000); r <= 0xe007f; r++ {
		list = append(list, r)
	}
	for _, r := range list {
		mark := fmt.Sprintf("<U+%04X>", r)
		for _, before := range []string{"", "a\nb\n"} {
			c, hidden := describeText(before, "a\n// note"+string(r)+"evil()\nb\n")
			if hidden == "" || !strings.Contains(c.Diff, "+// note"+mark+"evil()") {
				t.Errorf("U+%04X: held for %q, diff %q", r, hidden, c.Diff)
			}
		}
		if r != 0x2000 && r != 0x2003 && r != 0x200a && r != 0x205f && r != 0x3000 && r != 0x1680 && !hidesText("a"+string(r)) {
			t.Errorf("U+%04X is fine in a name", r)
		}
	}
}

// TestNormalTextIsNotHeld: a question about every file is a question nobody
// reads.
func TestNormalTextIsNotHeld(t *testing.T) {
	for _, s := range []string{"é ß 漢字 العربية\n", "⚙️ 👩‍💻 ❤️ 1️⃣ 🏳️‍🌈\n", "a\r\nb\r\n", "\t\t\t\tx := 1\n", strings.Repeat(" ", 40) + "x\n", "a     // comment\n",
		"prix\u00a0: 5\u202f€\n", "x" + strings.Repeat(" ", 200) + "\n", strings.Repeat("-", 300) + "\n"} {
		if c, hidden := describeText("", s); hidden != "" {
			t.Errorf("%q: %s\n%s", s, hidden, c.Diff)
		}
	}
	// What was there before is not this change's.
	if _, hidden := describeText("a\u200b\nb\n", "a\u200b\nc\n"); hidden != "" {
		t.Error(hidden)
	}
	// Joiners and selectors hide text when they do not belong to an emoji.
	for _, s := range []string{"a\ufe0f\n", "⚙\ufe0f\ufe0f\n", "👩\u200da\n", "\u200d👩\n"} {
		if _, hidden := describeText("", s); hidden == "" {
			t.Errorf("%q is not held", s)
		}
	}
}

// TestCodeBehindSpaces: 400 spaces put the rest of the line off the screen.
func TestCodeBehindSpaces(t *testing.T) {
	for _, gap := range []string{strings.Repeat(" ", 400), strings.Repeat("\t", 100), strings.Repeat("\u00a0", 400), strings.Repeat(" \t", 60), strings.Repeat(" ", 61)} {
		for _, line := range []string{"ok();" + gap + "evil()", gap + "evil()"} {
			for _, before := range []string{"", "a\nb\n"} {
				c, hidden := describeText(before, "a\n"+line+"\nb\n")
				if hidden == "" || !strings.Contains(c.Diff, " spaces>evil()") {
					t.Errorf("%q: held for %q, diff %q", line[:10], hidden, c.Diff)
				}
			}
		}
	}
}

// TestCodeBehindEmptyLines is the same trick from top to bottom.
func TestCodeBehindEmptyLines(t *testing.T) {
	c, hidden := describeText("", "ok()\n"+strings.Repeat("\n", 200)+"evil()\n")
	if hidden == "" || !strings.Contains(c.Diff, "200 empty lines") {
		t.Errorf("held for %q", hidden)
	}
}
