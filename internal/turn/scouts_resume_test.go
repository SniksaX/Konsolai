package turn

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// TestUpdateStoredAgentRunPersistsMergedTranscript pins group 3f persistence:
// a resumed agent's merged transcript and accumulated tokens are written back
// to the existing agent_runs row (no new row, no schema change).
func TestUpdateStoredAgentRunPersistsMergedTranscript(t *testing.T) {
	ctx := context.Background()
	svc := session.NewMemory(session.MemoryOptions{})
	mem := memory.NewGuardService(svc, nil)
	id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: t.TempDir(), Mode: "act", Model: "m", Title: "lead"})
	if err != nil {
		t.Fatal(err)
	}
	ended := time.Now()
	if _, err := svc.RecordAgentRun(ctx, id, store.AgentRun{
		Turn: 1, Agent: "a1", Task: "find main", Status: "done", Model: "m",
		StartedAt: time.Now(), EndedAt: &ended, TokensIn: 100, TokensOut: 20,
		Transcript: []byte(`[{"role":"user","content":"find main"}]`),
	}); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Mem: mem, Profile: config.Builtin()}
	merged := []llm.Message{
		{Role: llm.RoleUser, Content: "find main"},
		{Role: llm.RoleUser, Content: "follow up"},
		{Role: llm.RoleAssistant, Content: "tests pass"},
	}
	raw, _ := json.Marshal(merged)
	r.updateStoredAgentRun(ctx, id, 1, scout.Result{
		ID: "a1", Status: "done", Summary: "tests pass", TokensIn: 120, TokensOut: 30, Transcript: merged,
	})
	_ = raw
	runs, err := svc.ListAgentRuns(ctx, id)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs %v err %v", runs, err)
	}
	if runs[0].TokensIn != 120 || runs[0].TokensOut != 30 || runs[0].Summary != "tests pass" {
		t.Fatalf("row facts %+v", runs[0])
	}
	var stored []llm.Message
	if err := json.Unmarshal(runs[0].Transcript, &stored); err != nil || len(stored) != len(merged) || stored[1].Content != "follow up" {
		t.Fatalf("stored transcript %s (%v)", runs[0].Transcript, err)
	}
}
