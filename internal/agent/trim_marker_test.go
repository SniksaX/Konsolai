package agent

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/llm"
)

func toolPair(id, name, out string) []llm.Message {
	return []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: id, Type: "function", Function: llm.FunctionCall{Name: name, Arguments: `{}`}}}},
		{Role: llm.RoleTool, ToolCallID: id, Content: out},
	}
}

// TestAggressiveTrimMarksWhatItCutAndKeepsTheNewestResultWhole: after a cutoff
// older tool results are shortened with an explicit "[elided: N bytes]" marker
// (never mid-character), and the newest tool result is sent whole.
func TestAggressiveTrimMarksWhatItCutAndKeepsTheNewestResultWhole(t *testing.T) {
	old := strings.Repeat("é", 600) // 1200 bytes, two bytes per rune
	mid := strings.Repeat("m", 900)
	newest := strings.Repeat("n", 5000)
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "system"},
		{Role: llm.RoleUser, Content: "task"},
	}
	msgs = append(msgs, toolPair("a", "read_file", old)...)
	msgs = append(msgs, toolPair("b", "read_file", mid)...)
	msgs = append(msgs, toolPair("c", "read_file", newest)...)

	out := aggressiveTrim(msgs, 1)
	var results []string
	for _, m := range out {
		if m.Role == llm.RoleTool {
			results = append(results, m.Content)
		}
	}
	if len(results) == 0 {
		t.Fatal("no tool result survived")
	}
	if last := results[len(results)-1]; last != newest {
		t.Fatalf("the newest result was cut: %d bytes, want %d", len(last), len(newest))
	}
	for _, r := range results[:len(results)-1] {
		if len(r) > 400+len("\n[elided: 1000 bytes]") {
			t.Fatalf("an older result was kept at %d bytes", len(r))
		}
	}
	cutSeen := false
	for _, r := range results[:len(results)-1] {
		if !utf8.ValidString(r) {
			t.Errorf("a cut result is not valid UTF-8: %q", r[len(r)-10:])
		}
		if strings.Contains(r, "[elided: ") && strings.HasSuffix(r, " bytes]") {
			cutSeen = true
		}
	}
	if len(results) > 1 && !cutSeen {
		t.Fatalf("older results were cut with no marker: %q", results[:len(results)-1])
	}
}
