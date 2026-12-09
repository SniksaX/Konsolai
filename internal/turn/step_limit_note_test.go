package turn

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// TestStoredStepLimitNoteIsASystemNoteForReplay pins the replay side of Group
// 3c/6b: a stored step-limit note reloads (terminal resume and the web session
// detail both read these rows) as a system message, never as the last user
// message, so a continuation never mistakes the internal instruction for the
// user's words.
func TestStoredStepLimitNoteIsASystemNoteForReplay(t *testing.T) {
	ctx := context.Background()
	svc := session.NewMemory(session.MemoryOptions{})
	guard := memory.NewGuardService(svc, nil)
	id, err := svc.CreateSession(ctx, store.NewSession{
		Profile: "step-limit", CWD: t.TempDir(), Mode: "answer", Model: "test", Title: "create a python project",
	})
	if err != nil {
		t.Fatal(err)
	}
	seq, err := svc.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: "user", Content: "create a python project"}); err != nil {
		t.Fatal(err)
	}
	seq, _ = svc.NextSeq(ctx, id)
	if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: "assistant", Content: "started"}); err != nil {
		t.Fatal(err)
	}
	seq, _ = svc.NextSeq(ctx, id)
	if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: "system", Content: agent.MaxStepsNote}); err != nil {
		t.Fatal(err)
	}

	history := LoadStoredHistory(ctx, guard, id)
	noteRole := llm.Role("")
	userMessages := 0
	for _, message := range history {
		if message.Content == agent.MaxStepsNote {
			noteRole = message.Role
		}
		if message.Role == llm.RoleUser {
			userMessages++
		}
	}
	if noteRole != llm.RoleSystem {
		t.Fatalf("replayed step-limit note role %q, want system: %+v", noteRole, history)
	}
	if userMessages != 1 {
		t.Fatalf("%d replayed user messages, want only the typed one: %+v", userMessages, history)
	}
	if got := lastUserOf(history); got != "create a python project" {
		t.Fatalf("last user for continuation %q, want the typed request", got)
	}
}
