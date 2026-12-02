package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// newLLMCallSession creates one session for the trajectory-detail tests.
func newLLMCallSession(t *testing.T, s *Store, title string) string {
	t.Helper()
	ctx := context.Background()
	pid, err := s.UpsertProject(ctx, "/work/app", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", ProjectID: &pid, CWD: "/work/app", Mode: "answer", Title: title})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func intPtr(n int) *int       { return &n }
func int64Ptr(n int64) *int64 { return &n }

// TestLLMCallsRecordAndList covers the additive llm_calls table: sequence
// assignment per session, the nullable fields, the tool-call JSON round trip and
// per-session isolation.
func TestLLMCallsRecordAndList(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := newLLMCallSession(t, s, "trajectory")
	other := newLLMCallSession(t, s, "other")

	started := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	calls := []LLMCall{
		{
			Turn: 1, Step: 1, Model: "test-model", StartedAt: started,
			DurationMS: 1200, FirstTokenMS: int64Ptr(300), GenerationMS: int64Ptr(800),
			PromptTokens: intPtr(100), CompletionTokens: intPtr(40), ReasoningTokens: intPtr(7),
			ReasoningText: "the provider returned this",
			ToolCalls:     []byte(`[{"id":"call-1","name":"write_file","arguments":"{\"path\":\"a.txt\"}"}]`),
		},
		{Turn: 1, Step: 2, Model: "", StartedAt: started.Add(time.Second)},
	}
	for i, call := range calls {
		seq, err := s.RecordLLMCall(ctx, id, call)
		if err != nil {
			t.Fatalf("record call %d: %v", i, err)
		}
		if seq != i+1 {
			t.Fatalf("call %d got seq %d, want %d", i, seq, i+1)
		}
	}
	if _, err := s.RecordLLMCall(ctx, other, LLMCall{Turn: 1, Step: 1, StartedAt: started}); err != nil {
		t.Fatal(err)
	}

	got, err := s.ListLLMCalls(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d calls, want 2", len(got))
	}
	first := got[0]
	if first.Seq != 1 || first.Turn != 1 || first.Step != 1 || first.Model != "test-model" {
		t.Fatalf("first row %+v", first)
	}
	if first.DurationMS != 1200 || first.FirstTokenMS == nil || *first.FirstTokenMS != 300 ||
		first.GenerationMS == nil || *first.GenerationMS != 800 {
		t.Fatalf("first timing %+v", first)
	}
	if first.PromptTokens == nil || *first.PromptTokens != 100 || first.CompletionTokens == nil || *first.CompletionTokens != 40 ||
		first.ReasoningTokens == nil || *first.ReasoningTokens != 7 {
		t.Fatalf("first tokens %+v", first)
	}
	if first.ReasoningText != "the provider returned this" {
		t.Fatalf("reasoning text %q", first.ReasoningText)
	}
	var blocks []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}
	if err := json.Unmarshal(first.ToolCalls, &blocks); err != nil {
		t.Fatalf("tool calls %q: %v", first.ToolCalls, err)
	}
	if len(blocks) != 1 || blocks[0].ID != "call-1" || blocks[0].Name != "write_file" {
		t.Fatalf("tool call blocks %+v", blocks)
	}
	if !first.StartedAt.Equal(started) {
		t.Fatalf("started_at %v, want %v", first.StartedAt, started)
	}
	second := got[1]
	if second.FirstTokenMS != nil || second.GenerationMS != nil || second.PromptTokens != nil ||
		second.CompletionTokens != nil || second.ReasoningTokens != nil || second.ToolCalls != nil || second.ReasoningText != "" {
		t.Fatalf("unknown data was invented: %+v", second)
	}

	otherCalls, err := s.ListLLMCalls(ctx, other)
	if err != nil || len(otherCalls) != 1 {
		t.Fatalf("other session calls %v err=%v", otherCalls, err)
	}
}

// TestLLMCallsRegenerateTail proves the re-run turn's calls are removed with
// the messages they describe, and earlier turns stay.
func TestLLMCallsRegenerateTail(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := newLLMCallSession(t, s, "trajectory")
	appendPair := func(user, assistant string, turn int) {
		t.Helper()
		seq, err := s.NextSeq(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AppendMessage(ctx, id, seq, Message{Role: "user", Content: user}); err != nil {
			t.Fatal(err)
		}
		seq, err = s.NextSeq(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AppendMessage(ctx, id, seq, Message{Role: "assistant", Content: assistant}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.RecordLLMCall(ctx, id, LLMCall{Turn: turn, Step: 1, StartedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	appendPair("first", "answer one", 1)
	appendPair("second", "answer two", 2)
	if calls, _ := s.ListLLMCalls(ctx, id); len(calls) != 2 {
		t.Fatalf("%d calls before regenerate", len(calls))
	}
	if _, err := s.DeleteRegenerateTail(ctx, "p", id); err != nil {
		t.Fatalf("delete regenerate tail: %v", err)
	}
	calls, err := s.ListLLMCalls(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0].Turn != 1 {
		t.Fatalf("calls after regenerate %+v, want only turn 1", calls)
	}
	msgs, err := s.LoadMessages(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	// The last user message stays (it is the regenerate point); only its tail
	// is removed.
	if len(msgs) != 3 || msgs[2].Role != "user" {
		t.Fatalf("%d messages after regenerate, want the first pair plus the re-run user message: %+v", len(msgs), msgs)
	}
}
