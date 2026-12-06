package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// TestAgentRunsRecordAndList covers the additive agent_runs table: the parent
// action resolved from its tool call id, the round trip of every field and
// per-session isolation. The parent's own messages and actions are unchanged.
func TestAgentRunsRecordAndList(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := newLLMCallSession(t, s, "scouts")
	other := newLLMCallSession(t, s, "other")

	seq, err := s.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(ctx, id, seq, Message{Role: "user", Content: "map the repo"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordAction(ctx, ActionIn{SessionID: id, Seq: seq, Tool: "scout", Kind: "read_only",
		Decision: "auto", ToolCallID: "call-scout", Args: []byte(`{"tasks":["a","b"]}`)}); err != nil {
		t.Fatal(err)
	}
	var actionID int64
	if err := s.pool.QueryRow(ctx, `SELECT id FROM actions WHERE session_id = $1::uuid AND tool_call_id = 'call-scout'`, id).Scan(&actionID); err != nil {
		t.Fatal(err)
	}

	started := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	ended := started.Add(3 * time.Second)
	transcript := []byte(`[{"role":"user","content":"a"},{"role":"assistant","content":"found it"}]`)
	runs := []AgentRun{
		{Turn: 1, ToolCallID: "call-scout", Agent: "a1", Task: "a", Status: "done", Model: "m",
			TokensIn: 120, TokensOut: 30, StartedAt: started, EndedAt: &ended, Summary: "found it", Transcript: transcript},
		{Turn: 1, ToolCallID: "call-scout", Agent: "a2", Task: "b", Status: "failed", Model: "m",
			StartedAt: started, EndedAt: &ended, Error: "model unreachable"},
		{Turn: 1, ToolCallID: "call-missing", Agent: "a3", Task: "c", Status: "stopped", StartedAt: started},
	}
	for i, run := range runs {
		if _, err := s.RecordAgentRun(ctx, id, run); err != nil {
			t.Fatalf("record run %d: %v", i, err)
		}
	}
	if _, err := s.RecordAgentRun(ctx, other, AgentRun{Turn: 1, Agent: "a1", StartedAt: started}); err != nil {
		t.Fatal(err)
	}

	got, err := s.ListAgentRuns(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("%d runs, want 3", len(got))
	}
	first := got[0]
	if first.ParentActionID == nil || *first.ParentActionID != actionID || first.ToolCallID != "call-scout" {
		t.Fatalf("first parent %+v, want action %d", first, actionID)
	}
	if first.Agent != "a1" || first.Task != "a" || first.Status != "done" || first.Model != "m" ||
		first.TokensIn != 120 || first.TokensOut != 30 || first.Summary != "found it" || first.Error != "" {
		t.Fatalf("first row %+v", first)
	}
	if !first.StartedAt.Equal(started) || first.EndedAt == nil || !first.EndedAt.Equal(ended) {
		t.Fatalf("first times %v %v", first.StartedAt, first.EndedAt)
	}
	var msgs []map[string]string
	if err := json.Unmarshal(first.Transcript, &msgs); err != nil || len(msgs) != 2 || msgs[1]["content"] != "found it" {
		t.Fatalf("transcript %q err=%v", first.Transcript, err)
	}
	if got[1].Status != "failed" || got[1].Error != "model unreachable" || got[1].Transcript != nil {
		t.Fatalf("second row %+v", got[1])
	}
	if got[2].ParentActionID != nil || got[2].ToolCallID != "" || got[2].EndedAt != nil {
		t.Fatalf("unmatched call invented a parent: %+v", got[2])
	}

	// Child rows never reach the parent's messages or actions.
	stored, err := s.LoadMessages(ctx, id)
	if err != nil || len(stored) != 1 {
		t.Fatalf("parent messages %d err=%v", len(stored), err)
	}
	actionsAfter, err := s.ListActions(ctx, id)
	if err != nil || len(actionsAfter) != 1 || actionsAfter[0].Tool != "scout" {
		t.Fatalf("parent actions %+v err=%v", actionsAfter, err)
	}

	otherRuns, err := s.ListAgentRuns(ctx, other)
	if err != nil || len(otherRuns) != 1 {
		t.Fatalf("other session runs %v err=%v", otherRuns, err)
	}
}

// TestAgentRunsRegenerateTail proves the re-run turn's scout runs go with the
// messages they belong to, and earlier turns stay.
func TestAgentRunsRegenerateTail(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := newLLMCallSession(t, s, "scouts")
	for turn, text := range []string{"first", "second"} {
		for _, role := range []string{"user", "assistant"} {
			seq, err := s.NextSeq(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.AppendMessage(ctx, id, seq, Message{Role: role, Content: text}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.RecordAgentRun(ctx, id, AgentRun{Turn: turn + 1, Agent: "a1", StartedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DeleteRegenerateTail(ctx, "p", id); err != nil {
		t.Fatalf("delete regenerate tail: %v", err)
	}
	runs, err := s.ListAgentRuns(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].Turn != 1 {
		t.Fatalf("runs after regenerate %+v, want only turn 1", runs)
	}
}
