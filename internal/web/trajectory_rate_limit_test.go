package web

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// TestTrajectoryShowsRateLimitSpansInsideTheCallStep: the step whose call spent
// two 429 waits carries two spans and the total wait apart from the model
// time; the step whose row has NULL rate_limits is the same JSON as before
// (no rate_limits key, no wait in its timing).
func TestTrajectoryShowsRateLimitSpansInsideTheCallStep(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	ctx := context.Background()
	id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Title: "429"})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []store.Message{{Role: "user", Content: "q"}, {Role: "assistant", Content: "waited"}, {Role: "user", Content: "q2"}, {Role: "assistant", Content: "plain"}} {
		seq, err := svc.NextSeq(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.AppendMessage(ctx, id, seq, m); err != nil {
			t.Fatal(err)
		}
	}
	started := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	if _, err := svc.RecordLLMCall(ctx, id, store.LLMCall{Turn: 1, Step: 1, Model: "m", StartedAt: started, DurationMS: 900,
		RateLimits: []byte(`[{"attempt":1,"retry_after_s":2,"waited_ms":2001},{"attempt":2,"retry_after_s":3,"waited_ms":3002}]`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecordLLMCall(ctx, id, store.LLMCall{Turn: 2, Step: 1, Model: "m", StartedAt: started.Add(time.Minute), DurationMS: 400}); err != nil {
		t.Fatal(err)
	}
	srv, err := New(Options{Sessions: svc, CWD: "/work/app", Profile: "p", History: "not-saved", Approval: "ask", Port: 0, Token: "exchange-token", Dist: distFS()})
	if err != nil {
		t.Fatal(err)
	}
	client, base := exchange(t, srv.Handler())
	resp := do(t, base, client, http.MethodGet, "/api/sessions/"+id+"/trajectory", nil)
	defer resp.Body.Close()
	var body struct {
		Events []map[string]json.RawMessage `json:"events"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	var calls []map[string]json.RawMessage
	for _, ev := range body.Events {
		if string(ev["kind"]) == `"ASSISTANT"` {
			calls = append(calls, ev)
		}
	}
	if len(calls) != 2 {
		t.Fatalf("%d assistant events, want 2", len(calls))
	}
	var spans []struct {
		Attempt     int   `json:"attempt"`
		RetryAfterS int   `json:"retry_after_s"`
		WaitedMS    int64 `json:"waited_ms"`
	}
	if err := json.Unmarshal(calls[0]["rate_limits"], &spans); err != nil || len(spans) != 2 {
		t.Fatalf("spans %s err=%v, want two", calls[0]["rate_limits"], err)
	}
	if spans[0].Attempt != 1 || spans[0].RetryAfterS != 2 || spans[0].WaitedMS != 2001 || spans[1].Attempt != 2 {
		t.Fatalf("spans %+v", spans)
	}
	var timing map[string]json.RawMessage
	_ = json.Unmarshal(calls[0]["timing"], &timing)
	if string(timing["duration_ms"]) != "900" || string(timing["rate_limit_wait_ms"]) != "5003" {
		t.Fatalf("timing %v: model time 900 and wait 5003 expected apart", timing)
	}
	if _, ok := calls[1]["rate_limits"]; ok {
		t.Fatalf("a NULL row gained rate_limits: %s", calls[1]["rate_limits"])
	}
	var plain map[string]json.RawMessage
	_ = json.Unmarshal(calls[1]["timing"], &plain)
	if _, ok := plain["rate_limit_wait_ms"]; ok || string(plain["duration_ms"]) != "400" {
		t.Fatalf("a NULL row's timing changed: %v", plain)
	}
}
