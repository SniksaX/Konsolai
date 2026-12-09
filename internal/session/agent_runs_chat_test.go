package session

import (
	"context"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// TestUpdateAgentRunTranscript pins the agent-chat write-back (group 3e): the
// resumed conversation replaces the stored transcript and follow-up facts on
// the same run row, with no new row and no schema change.
func TestUpdateAgentRunTranscript(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(MemoryOptions{})
	id, err := m.CreateSession(ctx, store.NewSession{Profile: "p", CWD: t.TempDir(), Mode: "act", Model: "m", Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	ended := time.Now()
	rowID, err := m.RecordAgentRun(ctx, id, store.AgentRun{
		Turn: 1, Agent: "a1", Task: "find main", Status: "done", Model: "m",
		StartedAt: time.Now(), EndedAt: &ended, Summary: "found", Transcript: []byte(`[{"role":"user","content":"find main"}]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	updated := []byte(`[{"role":"user","content":"find main"},{"role":"user","content":"follow up"},{"role":"assistant","content":"done"}]`)
	if err := m.UpdateAgentRunTranscript(ctx, id, 1, "a1", store.AgentRun{
		Transcript: updated, TokensIn: 11, TokensOut: 7, Status: "done", Summary: "followed up", EndedAt: &ended,
	}); err != nil {
		t.Fatal(err)
	}
	runs, err := m.ListAgentRuns(ctx, id)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs %v err %v", runs, err)
	}
	if runs[0].ID != rowID || string(runs[0].Transcript) != string(updated) || runs[0].TokensIn != 11 || runs[0].Summary != "followed up" {
		t.Fatalf("updated run %+v", runs[0])
	}
}
