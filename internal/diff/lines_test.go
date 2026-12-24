package diff

import (
	"strings"
	"testing"
)

// TestKindsGoByPlace: an added line can start with "++ b/" and a removed one
// with "-- a/". Neither is a file header.
func TestKindsGoByPlace(t *testing.T) {
	for name, c := range map[string]struct{ text, kinds string }{
		"edit":        {Unified("x", "a\n-- a/x\nb\n", "a\n++ b/x\nb\n", 3), "hh@ -+ "},
		"new":         {Unified("x", "", "++ b/x\n+++ c\n", 3), "hh@++"},
		"two files":   {Unified("x", "a\n", "b\n", 3) + Unified("y", "a\n", "b\n", 3), "hh@-+hh@-+"},
		"no newline":  {Unified("x", "a", "b", 3), "hh@-h+h"},
		"git header":  {"diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-a\n+b\n", "hhh@-+"},
		"marked":      {"--- a/x\n+++ b/x\n@@ -1,1 +1,2 @@\n a\n(70 empty lines above)\n+++ b/x\n", "hh@  +"},
		"bare":        {"+one\n-two\n", "+-"},
		"cut":         {"--- a/x\n+++ b/x\n@@ -1,1 +1,9 @@\n-a\n+++ b\n", "hh@-+"},
		"broken hunk": {"@@ what\n+++ b/x\n+c\n", "@h+"},
	} {
		var got strings.Builder
		for _, k := range Kinds(strings.Split(strings.TrimSuffix(c.text, "\n"), "\n")) {
			got.WriteByte(byte(k))
		}
		if got.String() != c.kinds {
			t.Errorf("%s: %q, want %q in\n%s", name, got.String(), c.kinds, c.text)
		}
	}
	if a, r := Count(Unified("x", "-- a/x\n", "++ b/x\n+\n", 3)); a != 2 || r != 1 {
		t.Errorf("counted +%d -%d", a, r)
	}
}
