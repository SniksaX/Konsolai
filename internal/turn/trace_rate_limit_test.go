package turn

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestRateLimitWaitsReachTheRowAndTheFrame: a call that spent two 429 waits
// stores both in its llm_calls row and sends both in its model_call frame; a
// normal call stores NULL and sends none.
func TestRateLimitWaitsReachTheRowAndTheFrame(t *testing.T) {
	r, svc, id, sink := traceFixture(t)
	ctx := context.Background()
	appendTraceMessage(t, svc, id, "user", "question")
	r.trace.Store(r.beginTrajectory(id))
	tap := &sessionTap{trace: r.trace.Load()}
	started := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	r.trace.Load().onCall(llm.CallTrace{Model: "m", StartedAt: started, Duration: 900 * time.Millisecond,
		RateLimits: []llm.RateLimitWait{{Attempt: 1, RetryAfterS: 2, WaitedMS: 2001}, {Attempt: 2, RetryAfterS: 3, WaitedMS: 3002}}})
	if err := tap.Message(ctx, llm.Message{Role: llm.RoleAssistant, Content: "after the waits"}); err != nil {
		t.Fatal(err)
	}
	r.trace.Load().onCall(llm.CallTrace{Model: "m", StartedAt: started.Add(time.Minute), Duration: 400 * time.Millisecond})
	if err := tap.Message(ctx, llm.Message{Role: llm.RoleAssistant, Content: "normal"}); err != nil {
		t.Fatal(err)
	}
	rows, err := svc.ListLLMCalls(ctx, id)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows %+v err=%v", rows, err)
	}
	var waits []llm.RateLimitWait
	if err := json.Unmarshal(rows[0].RateLimits, &waits); err != nil {
		t.Fatalf("stored waits %q: %v", rows[0].RateLimits, err)
	}
	if len(waits) != 2 || waits[0] != (llm.RateLimitWait{Attempt: 1, RetryAfterS: 2, WaitedMS: 2001}) || waits[1].Attempt != 2 {
		t.Fatalf("stored waits %+v", waits)
	}
	if rows[0].DurationMS != 900 {
		t.Fatalf("model time %d counts the waits", rows[0].DurationMS)
	}
	if rows[1].RateLimits != nil {
		t.Fatalf("a normal call stored waits: %s", rows[1].RateLimits)
	}
	var frames []event.ModelCall
	for _, e := range sink.snapshot() {
		if c, ok := e.(event.ModelCall); ok {
			frames = append(frames, c)
		}
	}
	if len(frames) != 2 || len(frames[0].RateLimits) != 2 || frames[0].RateLimits[1].RetryAfterS != 3 || frames[1].RateLimits != nil {
		t.Fatalf("frames %+v", frames)
	}
	raw, _ := json.Marshal(frames[1])
	if json.Valid(raw) && containsKey(raw, "rate_limits") {
		t.Fatalf("a normal frame carries rate_limits: %s", raw)
	}
}

func containsKey(raw []byte, key string) bool {
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	_, ok := m[key]
	return ok
}
