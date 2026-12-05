package web

import (
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// 0.7.1 A24/A8: the session detail carries stats for EVERY turn, keyed by the
// user message seq. The evidence: a 9-action, 2-file build turn that took
// 32.9 s was reported as "actions 0, files 0, 39.4 s" once a second message
// was sent, because the action boundary was the LAST user message and the end
// was the session's last activity.
func TestV071TurnStatsPerTurn(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 14, 25, 5, 0, time.UTC)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	ptr := func(n int) *int { return &n }
	msgs := []store.Message{
		{Seq: 1, Role: "user", Content: "create the app", CreatedAt: at(0)},
		{Seq: 2, Role: "assistant", CreatedAt: at(3000)},
		{Seq: 11, Role: "tool", CreatedAt: at(31000)},
		{Seq: 12, Role: "assistant", Content: "done", CreatedAt: at(32900)},
		{Seq: 13, Role: "user", Content: "what does it do?", CreatedAt: at(60000)},
	}
	var acts []store.ActionRow
	for i := 0; i < 9; i++ {
		started := at(3000 + i*3000)
		acts = append(acts, store.ActionRow{Seq: 2 + i, Tool: "run_shell", StartedAt: &started, DurationMS: 100})
	}
	changes := []store.FileChangeRow{{Seq: 4, Path: "src/db.ts"}, {Seq: 6, Path: "src/app.ts"}}
	calls := []store.LLMCall{
		{Turn: 1, Model: "good", StartedAt: at(500), DurationMS: 2000, PromptTokens: ptr(100), CompletionTokens: ptr(10)},
		{Turn: 1, Model: "good", StartedAt: at(31000), DurationMS: 1800, PromptTokens: ptr(200), CompletionTokens: ptr(20)},
	}
	turns := turnStatsList(msgs, 1, calls, acts, changes)
	if len(turns) != 2 {
		t.Fatalf("%d turns, want one per user message: %+v", len(turns), turns)
	}
	first := turns[0]
	if first.Turn != 1 || first.UserSeq != 1 || first.Actions != 9 || first.FilesChanged != 2 {
		t.Fatalf("first turn %+v, want turn 1 user_seq 1 with 9 actions and 2 files", first)
	}
	if first.DurationMS != 32900 {
		t.Fatalf("first turn duration %d ms, want 32900 (user message to the last recorded event)", first.DurationMS)
	}
	if first.PromptTokens != 300 || first.CompletionTokens != 30 || first.ModelCalls != 2 || first.Model != "good" {
		t.Fatalf("first turn model facts %+v", first)
	}
	if first.StartedAt != "2026-12-05T14:25:05Z" {
		t.Fatalf("first turn started_at %q", first.StartedAt)
	}
	second := turns[1]
	if second.Turn != 2 || second.UserSeq != 13 || second.Actions != 0 || second.FilesChanged != 0 || second.ModelCalls != 0 {
		t.Fatalf("second turn %+v", second)
	}

	// A paged detail starts at a later turn: the ordinal of its first user
	// message still matches the llm_calls turn numbers.
	paged := turnStatsList(msgs[4:], 2, []store.LLMCall{{Turn: 2, Model: "good", StartedAt: at(60500), DurationMS: 900}}, nil, nil)
	if len(paged) != 1 || paged[0].Turn != 2 || paged[0].ModelCalls != 1 {
		t.Fatalf("paged turns %+v", paged)
	}
}
