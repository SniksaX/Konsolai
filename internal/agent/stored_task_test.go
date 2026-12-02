package agent

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// TestStoredTaskKeepsTheTypedUserMessage pins B2: the transcript records what
// the user typed while the model request may carry the model-only context the
// core appended (the terminal's clarification carry-over).
func TestStoredTaskKeepsTheTypedUserMessage(t *testing.T) {
	rec := &captureRecorder{}
	root := t.TempDir()
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	client, rep := newReplay(t, []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "f1", Type: "function",
			Function: llm.FunctionCall{Name: "finish", Arguments: `{"summary":"done"}`}}}},
	})
	task := "typed words\n\n<previous_exchange>\nUser: older\nAssistant: older answer\n</previous_exchange>"
	if err := testRun(context.Background(), Config{
		Client: client, Tools: tools.NewRegistry(g, io.Discard, nil, nil, nil),
		Confirmer: stubConfirm{d: interaction.Approve}, Out: io.Discard,
		Recorder: rec, StoredTask: "typed words", Intent: "act", MaxSteps: 5,
	}, "sys", task); err != nil {
		t.Fatal(err)
	}
	foundUser := false
	for _, msg := range rec.msgs {
		if msg.Role != llm.RoleUser {
			continue
		}
		foundUser = true
		if strings.Contains(msg.Content, "previous_exchange") || msg.Content != "typed words" {
			t.Fatalf("stored user message %q, want exactly the typed words", msg.Content)
		}
	}
	if !foundUser {
		t.Fatalf("no user message recorded: %+v", rec.msgs)
	}
	if len(rep.reqs) == 0 {
		t.Fatal("the model was never called")
	}
	modelSaw := false
	for _, msg := range rep.reqs[0] {
		if msg.Role == llm.RoleUser && strings.Contains(msg.Content, "previous_exchange") {
			modelSaw = true
		}
	}
	if !modelSaw {
		t.Fatalf("the model request lost the model-only context: %+v", rep.reqs[0])
	}
}
