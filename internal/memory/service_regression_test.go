package memory

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// TestGuardServiceDisabledMidTurn proves the v0.5.1 disabled/closed-store
// guarantees hold through the session service: a backend that fails mid-turn
// disables the guard, every later recorder/web/fact call is a harmless no-op,
// and nothing panics or changes the caller's result.
func TestGuardServiceDisabledMidTurn(t *testing.T) {
	ctx := context.Background()
	mem := session.NewMemory(session.MemoryOptions{})
	g := NewGuardService(mem, nil)
	if g.Disabled() || g.Service() == nil {
		t.Fatal("service guard is not live")
	}
	id, err := g.Service().CreateSession(ctx, store.NewSession{Profile: "p", Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	rec := NewRecorder(g, id, "/p")
	if err := rec.Message(ctx, llm.Message{Role: llm.RoleUser, Content: "before"}); err != nil {
		t.Fatal(err)
	}
	// Simulate the backend failing mid-turn (the store closes).
	mem.Close()
	if err := rec.Message(ctx, llm.Message{Role: llm.RoleAssistant, Content: "after"}); err != nil {
		t.Fatalf("recorder returned an error: %v", err)
	}
	if !g.Disabled() || g.Service() != nil {
		t.Fatal("guard did not disable after the service failed")
	}
	// Exit and flush paths continue through the disabled guard without panic.
	if err := rec.Action(ctx, agent.ActionRecord{Tool: "write_file", Decision: "code_running_refused"}); err != nil {
		t.Fatal(err)
	}
	// The sandbox must know that this change has no record. The other tools
	// ignore the answer.
	if err := rec.FileChange(ctx, tools.FileChange{Path: "a.txt"}); !errors.Is(err, errPaused) {
		t.Fatal(err)
	}
	g.Fail(errors.New("boom"))
	g.Fail(context.Canceled)
	cache := NewWebCache(g)
	if _, _, ok := cache.Get(ctx, "https://example.test"); ok {
		t.Fatal("disabled cache served an entry")
	}
	if err := cache.Put(ctx, "https://example.test", "t", "b", time.Minute); err != nil {
		t.Fatal(err)
	}
	facts := NewFactStore(g, "p", nil, id)
	if err := facts.Add(ctx, "x", "user"); err == nil {
		t.Fatal("disabled fact store accepted a fact")
	}
}
