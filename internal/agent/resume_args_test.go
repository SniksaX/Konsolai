package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestLeanResumeKeepsEveryArgumentStringValidJSON: replayed tool call arguments
// of 150, 250 and 3000 bytes, a long multibyte one and a cut one are all valid
// JSON after LeanResume. Short valid ones stay whole; long ones become an
// elided object with the size and a preview.
func TestLeanResumeKeepsEveryArgumentStringValidJSON(t *testing.T) {
	pad := func(n int) string { return `{"p":"` + strings.Repeat("x", n-8) + `"}` }
	long := `{"items":["` + strings.Repeat("é", 1500) + `"]}`
	cases := map[string]string{
		"150 bytes":   pad(150),
		"250 bytes":   pad(250),
		"3000 bytes":  pad(3000),
		"multibyte":   long,
		"already cut": `{"steps":["Call billy__analy`,
	}
	for name, args := range cases {
		hist := []llm.Message{
			{Role: llm.RoleUser, Content: "q"},
			{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "t", Arguments: args}}}},
			{Role: llm.RoleTool, ToolCallID: "c1", Content: "ok"},
			{Role: llm.RoleUser, Content: "again"},
		}
		got := LeanResume(hist, 0.30)[1].ToolCalls[0].Function.Arguments
		if !json.Valid([]byte(got)) {
			t.Errorf("%s: replayed arguments are not valid JSON (%d bytes)", name, len(got))
			continue
		}
		if len(args) <= resumeArgMax && json.Valid([]byte(args)) && got != args {
			t.Errorf("%s: a short valid argument string was changed", name)
		}
		if len(args) > resumeArgMax {
			var o struct {
				Elided  bool
				Bytes   int
				Preview string
			}
			if err := json.Unmarshal([]byte(got), &o); err != nil || !o.Elided || o.Bytes != len(args) || o.Preview == "" {
				t.Errorf("%s: elided object %+v err %v", name, o, err)
			}
		}
	}
}
