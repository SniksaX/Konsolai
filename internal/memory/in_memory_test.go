package memory

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// A session deleted while its turn still writes must not pause the history of
// the other sessions.
func TestInMemoryGuardSurvivesADeletedSession(t *testing.T) {
	ctx := context.Background()
	svc := session.NewMemory(session.MemoryOptions{})
	g := NewGuardService(svc, func(err error) { t.Fatalf("the guard reported %v", err) })
	if !g.InMemory() || NewGuard(nil, nil).InMemory() {
		t.Fatal("InMemory is wrong")
	}
	gone, _ := svc.CreateSession(ctx, store.NewSession{Profile: "p"})
	kept, _ := svc.CreateSession(ctx, store.NewSession{Profile: "p"})
	if _, err := svc.DeleteSession(ctx, "p", gone); err != nil {
		t.Fatal(err)
	}
	_ = NewRecorder(g, gone, "").Message(ctx, llm.Message{Role: llm.RoleAssistant, Content: "late"})
	_ = NewRecorder(g, kept, "").Message(ctx, llm.Message{Role: llm.RoleAssistant, Content: "answer"})
	if msgs, err := svc.LoadMessages(ctx, kept); err != nil || len(msgs) != 1 {
		t.Fatalf("messages %+v %v", msgs, err)
	}
}
