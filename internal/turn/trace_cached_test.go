package turn

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestCachedTokensReachTheRowAndTheFrame: a call whose provider reported its
// cached tokens stores them in llm_calls.cached_tokens and sends them on the
// model_call frame with the turn's context window; a call without a report
// stores NULL and its frame has no cached_tokens.
func TestCachedTokensReachTheRowAndTheFrame(t *testing.T) {
	r, svc, id, sink := traceFixture(t)
	ctx := context.Background()
	appendTraceMessage(t, svc, id, "user", "question")
	r.trace.Store(r.beginTrajectory(id))
	r.trace.Load().window = func() int { return 32768 }
	tap := &sessionTap{trace: r.trace.Load()}
	started := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	r.trace.Load().onCall(llm.CallTrace{Model: "m", StartedAt: started, Duration: 900 * time.Millisecond,
		Usage: llm.Usage{PromptTokens: 1200, CompletionTokens: 10, CachedTokens: 900, CachedReported: true}})
	if err := tap.Message(ctx, llm.Message{Role: llm.RoleAssistant, Content: "cached"}); err != nil {
		t.Fatal(err)
	}
	r.trace.Load().onCall(llm.CallTrace{Model: "m", StartedAt: started.Add(time.Minute), Duration: 400 * time.Millisecond,
		Usage: llm.Usage{PromptTokens: 1300, CompletionTokens: 10}})
	if err := tap.Message(ctx, llm.Message{Role: llm.RoleAssistant, Content: "unknown"}); err != nil {
		t.Fatal(err)
	}
	rows, err := svc.ListLLMCalls(ctx, id)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows %+v err=%v", rows, err)
	}
	if rows[0].CachedTokens == nil || *rows[0].CachedTokens != 900 {
		t.Fatalf("stored cached tokens %v", rows[0].CachedTokens)
	}
	if rows[1].CachedTokens != nil {
		t.Fatalf("an unreported count was stored: %d", *rows[1].CachedTokens)
	}
	var frames []event.ModelCall
	for _, e := range sink.snapshot() {
		if c, ok := e.(event.ModelCall); ok {
			frames = append(frames, c)
		}
	}
	if len(frames) != 2 || frames[0].CachedTokens == nil || *frames[0].CachedTokens != 900 || frames[0].ContextWindow != 32768 {
		t.Fatalf("frames %+v", frames)
	}
	raw, _ := json.Marshal(frames[1])
	if containsKey(raw, "cached_tokens") || !containsKey(raw, "context_window") {
		t.Fatalf("second frame %s", raw)
	}
}
