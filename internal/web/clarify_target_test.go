package web

import (
	"strings"
	"testing"
)

// TestClarifyRowTargetIsTheQuestion (v0.8.3): the ask_clarification row and
// its answered line show the question text, never the tool name, live and
// stored (both use toolCallView).
func TestClarifyRowTargetIsTheQuestion(t *testing.T) {
	args := `{"question":"Which database should the service use?\nPick one.","options":["Postgres","SQLite","MySQL"],"description":"Ask which store"}`
	view := toolCallView("ask_clarification", []byte(args), t.TempDir())
	if view.Target != "Which database should the service use?" {
		t.Fatalf("target %q, want the question's first line", view.Target)
	}
	if view.Path != "" {
		t.Fatalf("a question links no file: %q", view.Path)
	}
	long := `{"question":"` + strings.Repeat("q", 400) + `","options":["a","b","c"]}`
	if got := toolCallView("ask_clarification", []byte(long), "").Target; len([]rune(got)) > 301 {
		t.Fatalf("target not capped: %d runes", len([]rune(got)))
	}
	if got := toolCallView("ask_clarification", []byte(`{}`), "").Target; got != "" {
		t.Fatalf("no question: %q", got)
	}
}
