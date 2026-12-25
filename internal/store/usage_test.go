package store

import (
	"context"
	"testing"
	"time"
)

// TestUsageReportCachedTokens: /stats takes the cached tokens of the lead's calls
// from llm_calls, and the address from the model's last call.
func TestUsageReportCachedTokens(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := newLLMCallSession(t, s, "stats")
	for _, endpoint := range []string{"http://old.example.invalid/v1", "http://new.example.invalid/v1"} {
		if err := s.RecordTurnStat(ctx, TurnStat{SessionID: id, Intent: "answer", Model: "m", Endpoint: endpoint, PromptTokens: 100, CompletionTokens: 10, ModelMS: 1}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []LLMCall{
		{Turn: 1, Model: "m", PromptTokens: intPtr(100), CachedTokens: intPtr(80)},
		{Turn: 1, Model: "m", PromptTokens: intPtr(100)},
		{Turn: 1, Model: "m", PromptTokens: intPtr(500), CachedTokens: intPtr(400), Agent: "scout-1"},
		{Turn: 1, Model: "other", PromptTokens: intPtr(100), CachedTokens: intPtr(70)},
	} {
		c.StartedAt = time.Now()
		if _, err := s.RecordLLMCall(ctx, id, c); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := s.UsageReport(ctx, nil)
	if err != nil || len(rep.Models) != 1 {
		t.Fatalf("report %+v err=%v", rep, err)
	}
	if m := rep.Models[0]; m.PromptTokens != 200 || m.CachedTokens != 80 || m.Endpoint != "http://new.example.invalid/v1" {
		t.Fatalf("model %+v", m)
	}
	later := time.Now().Add(time.Hour)
	if rep, err = s.UsageReport(ctx, &later); err != nil || len(rep.Models) != 0 {
		t.Fatalf("empty window %+v err=%v", rep, err)
	}
}
