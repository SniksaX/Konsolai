package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// finishReply builds one assistant finish tool call with the given summary.
func finishReply(id, summary string) llm.Message {
	body, err := json.Marshal(map[string]string{"summary": summary})
	if err != nil {
		panic(err)
	}
	return assistant(call(id, "finish", string(body)))
}

// TestCompletedFinishStoresTheRealSummary pins the F12 server rule for a turn
// that ends with an executed finish call: the stored history keeps the
// tool_calls group valid with the REAL finish summary as the finish tool reply
// (never the synthetic "not executed: turn ended"), and the summary is also the
// final stored assistant message content, so a page can render the whole answer
// as markdown.
func TestCompletedFinishStoresTheRealSummary(t *testing.T) {
	const summary = "# Done\n\nAll **good**: `go test ./...` passes.\n\n- one\n- two\n"
	rec := &captureRecorder{}
	_, _, err := setupCfg(t, []llm.Message{finishReply("finish-1", summary)}, nil,
		Config{Recorder: rec, Intent: "act"})
	if err != nil {
		t.Fatalf("agent run: %v", err)
	}
	for _, message := range rec.msgs {
		if strings.Contains(message.Content, llm.MissingToolReply) {
			t.Fatalf("a completed turn stored the synthetic reply %q (%s)", message.Content, message.Role)
		}
	}
	var finishToolReply *llm.Message
	var assistantAnswer *llm.Message
	for index := range rec.msgs {
		message := &rec.msgs[index]
		if message.Role == llm.RoleTool && message.ToolCallID == "finish-1" {
			finishToolReply = message
		}
		if message.Role == llm.RoleAssistant && strings.TrimSpace(message.Content) == strings.TrimSpace(summary) {
			assistantAnswer = message
		}
	}
	if finishToolReply == nil {
		t.Fatalf("no tool reply for the finish call: %+v", rec.msgs)
	}
	if finishToolReply.Content != summary {
		t.Fatalf("finish tool reply content %q, want the real summary", finishToolReply.Content)
	}
	if assistantAnswer == nil {
		t.Fatalf("no assistant message carries the summary as the answer text: %+v", rec.msgs)
	}
	last := rec.msgs[len(rec.msgs)-1]
	if last.Role != llm.RoleAssistant || last.Content != summary {
		t.Fatalf("last stored message %+v, want the summary as the final assistant content", last)
	}
	if len(last.ToolCalls) != 0 {
		t.Fatalf("final assistant message carries tool calls: %+v", last)
	}
}

// TestInterruptedFinishStoresADistinctReply pins the F12 rule for a turn that
// ends before its finish call runs: the synthetic reply that keeps the stored
// history loadable still exists, but it is marked distinctly, so a page can
// tell an interrupted turn from a completed one and never render it as the turn
// summary.
func TestInterruptedFinishStoresADistinctReply(t *testing.T) {
	rec := &captureRecorder{}
	msgs := []llm.Message{
		{Role: llm.RoleUser, Content: "do the thing"},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "finish-1", Type: "function",
			Function: llm.FunctionCall{Name: "finish", Arguments: `{"summary":"done"}`}}}},
	}
	RecordMissingToolReplies(context.Background(), rec, msgs)
	if len(rec.msgs) != 1 {
		t.Fatalf("recorded %d synthetic replies, want 1", len(rec.msgs))
	}
	got := rec.msgs[0]
	if got.Content == llm.MissingToolReply {
		t.Fatalf("an interrupted finish got the generic reply %q", got.Content)
	}
	if !strings.Contains(got.Content, "before the finish call was executed") {
		t.Fatalf("interrupted finish reply %q is not distinguishable", got.Content)
	}
	if got.ToolCallID != "finish-1" {
		t.Fatalf("reply tool_call_id %q", got.ToolCallID)
	}
	// A non-finish call keeps the historical generic reply so the existing
	// frozen repair tests stay byte-identical.
	rec2 := &captureRecorder{}
	other := []llm.Message{
		{Role: llm.RoleUser, Content: "go"},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{testToolCall("c2")}},
	}
	RecordMissingToolReplies(context.Background(), rec2, other)
	if len(rec2.msgs) != 1 || rec2.msgs[0].Content != llm.MissingToolReply {
		t.Fatalf("non-finish synthetic reply %+v, want the historical constant", rec2.msgs)
	}
}

// TestCompletedFinishLongSummaryStaysWhole proves the answer text is stored
// whole (no display cap): the final assistant message is the full summary.
func TestCompletedFinishLongSummaryStaysWhole(t *testing.T) {
	summary := "# Turn summary\n\n" + strings.Repeat("- item with **bold** and `code`\n", 400)
	rec := &captureRecorder{}
	_, _, err := setupCfg(t, []llm.Message{finishReply("finish-1", summary)}, nil,
		Config{Recorder: rec, Intent: "act"})
	if err != nil {
		t.Fatalf("agent run: %v", err)
	}
	last := rec.msgs[len(rec.msgs)-1]
	if last.Role != llm.RoleAssistant || last.Content != summary {
		t.Fatalf("final assistant content is not the whole summary (got %d of %d bytes)", len(last.Content), len(summary))
	}
}
