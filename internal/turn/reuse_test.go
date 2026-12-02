package turn

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/tools"
)

type recordingRecorder struct {
	msgs []llm.Message
}

func (r *recordingRecorder) Message(_ context.Context, m llm.Message) error {
	r.msgs = append(r.msgs, m)
	return nil
}

func (r *recordingRecorder) Action(context.Context, agent.ActionRecord) error { return nil }

func (r *recordingRecorder) FileChange(context.Context, tools.FileChange) error { return nil }

// TestReuseUserRecorderDropsOnlyTheReplayedUserRow: a regenerated turn records
// the assistant and tool rows but never a second user row.
func TestReuseUserRecorderDropsOnlyTheReplayedUserRow(t *testing.T) {
	inner := &recordingRecorder{}
	rec := newReuseUserRecorder(inner)
	ctx := context.Background()
	for _, m := range []llm.Message{
		{Role: llm.RoleUser, Content: "replayed"},
		{Role: llm.RoleAssistant, Content: "answer"},
		{Role: llm.RoleTool, Content: "tool"},
		{Role: llm.RoleUser, Content: "a later user"},
	} {
		if err := rec.Message(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if len(inner.msgs) != 3 || inner.msgs[0].Role != llm.RoleAssistant || inner.msgs[1].Role != llm.RoleTool || inner.msgs[2].Content != "a later user" {
		t.Fatalf("recorded %+v, want no replayed user row", inner.msgs)
	}
}

// TestHistoryWithoutTrailingUser drops exactly the stored request message.
func TestHistoryWithoutTrailingUser(t *testing.T) {
	history := []llm.Message{
		{Role: llm.RoleUser, Content: "first"},
		{Role: llm.RoleAssistant, Content: "answer"},
		{Role: llm.RoleUser, Content: "replayed"},
	}
	got := historyWithoutTrailingUser(history)
	if len(got) != 2 || got[1].Content != "answer" {
		t.Fatalf("history %+v", got)
	}
	noUser := []llm.Message{{Role: llm.RoleAssistant, Content: "only"}}
	if got := historyWithoutTrailingUser(noUser); len(got) != 1 || got[0].Content != "only" {
		t.Fatalf("history without a trailing user changed: %+v", got)
	}
}
