package event

import (
	"encoding/json"
	"testing"
	"time"
)

// TestModelCallWireShape pins the versioned JSON of the F9 model_call kind:
// version 1, the contracted data keys, nulls for unknown measurements and the
// tool-call blocks as a JSON array.
func TestModelCallWireShape(t *testing.T) {
	first := int64(120)
	gen := int64(800)
	prompt := 100
	completion := 40
	reasoning := 7
	ev := ModelCall{
		Model:        "test-model",
		StartedAt:    time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC).Format(time.RFC3339),
		DurationMS:   1200,
		FirstTokenMS: &first,
		GenerationMS: &gen,
		PromptTokens: &prompt, CompletionTokens: &completion, ReasoningTokens: &reasoning,
		Reasoning: "provider reasoning",
		ToolCalls: []ToolCallBlock{{ID: "call-1", Name: "write_file", Arguments: `{"path":"a.txt"}`}},
	}
	raw, err := Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Version int             `json:"version"`
		Type    string          `json:"type"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Version != Version || wire.Type != "model_call" {
		t.Fatalf("envelope %s", raw)
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(wire.Data, &data); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"model", "started_at", "duration_ms", "first_token_ms", "generation_ms",
		"prompt_tokens", "completion_tokens", "reasoning_tokens", "reasoning", "tool_calls"} {
		if _, ok := data[key]; !ok {
			t.Errorf("model_call data missing %q: %s", key, raw)
		}
	}
	if string(data["reasoning"]) != `"provider reasoning"` {
		t.Errorf("reasoning %s", data["reasoning"])
	}
	var blocks []ToolCallBlock
	if err := json.Unmarshal(data["tool_calls"], &blocks); err != nil || len(blocks) != 1 ||
		blocks[0].ID != "call-1" || blocks[0].Name != "write_file" || blocks[0].Arguments != `{"path":"a.txt"}` {
		t.Fatalf("tool_calls %s err=%v", data["tool_calls"], err)
	}
}

// TestModelCallNullsAndRoundTrip keeps unknown data as JSON null and decodes
// the kind back to its value type.
func TestModelCallNullsAndRoundTrip(t *testing.T) {
	raw, err := Marshal(ModelCall{Model: "m", StartedAt: "2026-12-02T12:00:00Z", ToolCalls: []ToolCallBlock{}})
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]json.RawMessage
	var wire struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(wire.Data, &data); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"first_token_ms", "generation_ms", "prompt_tokens", "completion_tokens", "reasoning_tokens"} {
		if string(data[key]) != "null" {
			t.Errorf("%s is %s, want null", key, data[key])
		}
	}
	if string(data["tool_calls"]) != "[]" {
		t.Errorf("empty tool_calls %s, want []", data["tool_calls"])
	}
	decoded, err := Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	back, ok := decoded.(ModelCall)
	if !ok || back.Model != "m" || back.StartedAt != "2026-12-02T12:00:00Z" || back.ToolCalls == nil {
		t.Fatalf("decoded %#v", decoded)
	}
}

// TestModelCallIsLiveVisibility keeps the terminal/headless-ignore contract
// explicit: the kind is part of the live set, not a historical kind.
func TestModelCallIsLiveVisibility(t *testing.T) {
	if !IsLiveVisibility(ModelCall{}) {
		t.Fatal("model_call is not live-visibility")
	}
	if IsLiveVisibility(TurnEnded{}) {
		t.Fatal("turn_ended treated as live-visibility")
	}
}
