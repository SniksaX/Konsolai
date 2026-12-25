package store

import (
	"context"
	"testing"
	"time"
)

// TestUsageReportCachedTokens: /stats takes the cached tokens from llm_calls, also
// those of scouts, and the address from the lead's last call of the model.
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
		{Turn: 1, Model: "m", PromptTokens: intPtr(500), CompletionTokens: intPtr(7), CachedTokens: intPtr(400), Agent: "scout-1"},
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
	if m := rep.Models[0]; m.Calls != 3 || m.PromptTokens != 700 || m.CompletionTokens != 27 || m.CachedTokens != 480 || m.Endpoint != "http://new.example.invalid/v1" {
		t.Fatalf("model %+v", m)
	}
	if rep.Totals.Turns != 2 || rep.Totals.Tokens != 727 {
		t.Fatalf("a scout adds tokens and no turn: %+v", rep.Totals)
	}
	later := time.Now().Add(time.Hour)
	if rep, err = s.UsageReport(ctx, &later); err != nil || len(rep.Models) != 0 {
		t.Fatalf("empty window %+v err=%v", rep, err)
	}
}

// TestStatsAgreesWithUsage: /stats and the Consumption page count the same calls
// of a turn with a scout. A session from before scouts were stored has only the
// rows of turn_stats, and counts as it did.
func TestStatsAgreesWithUsage(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := newLLMCallSession(t, s, "agree")
	now := time.Now()
	for _, c := range []LLMCall{
		{Turn: 1, Model: "main", PromptTokens: intPtr(100), CompletionTokens: intPtr(10), CachedTokens: intPtr(60)},
		{Turn: 1, Model: "main", PromptTokens: intPtr(50), CompletionTokens: intPtr(5), Agent: "scout-1"},
		{Turn: 1, Model: "small", PromptTokens: intPtr(30), CompletionTokens: intPtr(3), CachedTokens: intPtr(20), Agent: "scout-2"},
		{Turn: 1, Model: "small", Agent: "scout-2"}, // the provider did not say
	} {
		c.StartedAt = now
		if _, err := s.RecordLLMCall(ctx, id, c); err != nil {
			t.Fatal(err)
		}
		if c.Agent == "" {
			if err := s.RecordTurnStat(ctx, TurnStat{SessionID: id, Intent: "act", Model: c.Model, Endpoint: "http://a.example.invalid/v1",
				PromptTokens: *c.PromptTokens, CompletionTokens: *c.CompletionTokens, ModelMS: 1}); err != nil {
				t.Fatal(err)
			}
		}
	}
	sess, err := s.SessionByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	since := now.Add(-time.Hour)
	used, err := s.Usage(ctx, sess.Profile, []UsageDay{{Day: "today", From: since, To: now.Add(time.Hour)}})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := s.UsageReport(ctx, &since)
	if err != nil || len(rep.Models) != 2 || len(used) != 2 {
		t.Fatalf("%+v %+v %v", rep, used, err)
	}
	for i, m := range rep.Models {
		if u := used[i]; m.Model != u.Model || m.PromptTokens != u.InputTokens || m.CompletionTokens != u.OutputTokens || m.CachedTokens != u.CachedTokens || m.Endpoint != u.Endpoint {
			t.Errorf("/stats %+v, Consumption %+v", m, u)
		}
	}
	if err := s.RecordTurnStat(ctx, TurnStat{SessionID: id, Intent: "act", Model: "old", Endpoint: "-", PromptTokens: 9, CompletionTokens: 1}); err != nil {
		t.Fatal(err)
	}
	if rep, err = s.UsageReport(ctx, nil); err != nil || rep.Totals.Tokens != 208 || rep.Models[1].PromptTokens != 9 {
		t.Errorf("with an old call: %+v %v", rep, err)
	}
}
