package turn

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestAgentCallsStoredWithAgent: a scout's completed model call is stored in
// llm_calls with the agent column and the lead's turn, its steps counted per
// agent; the lead's own rows keep an empty agent, and no second model_call
// frame is sent (the scout sink already forwards one). Reasoning is masked.
func TestAgentCallsStoredWithAgent(t *testing.T) {
	r, svc, id, sink := traceFixture(t)
	ctx := context.Background()
	appendTraceMessage(t, svc, id, "user", "question")
	r.trace.Store(r.beginTrajectory(id))
	tr := r.trace.Load()
	tap := &sessionTap{trace: tr}
	started := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	key := "sk-" + strings.Repeat("Q7", 20)
	tr.onCall(llm.CallTrace{Model: "lead", StartedAt: started, Duration: time.Second})
	if err := tap.Message(ctx, llm.Message{Role: llm.RoleAssistant, Content: "lead step"}); err != nil {
		t.Fatal(err)
	}
	record := r.agentCallTrace(ctx)
	if record == nil {
		t.Fatal("no agent call recorder while a trajectory is armed")
	}
	record("a1", llm.CallTrace{Model: "scout", StartedAt: started.Add(time.Second), Duration: time.Second,
		ReasoningText: "token " + key, Usage: llm.Usage{PromptTokens: 40, CompletionTokens: 5}})
	record("a1", llm.CallTrace{Model: "scout", StartedAt: started.Add(2 * time.Second), Duration: time.Second})
	record("a2", llm.CallTrace{Model: "scout", StartedAt: started.Add(3 * time.Second), Duration: time.Second})
	rows, err := svc.ListLLMCalls(ctx, id)
	if err != nil || len(rows) != 4 {
		t.Fatalf("rows %+v err=%v", rows, err)
	}
	want := []struct {
		agent string
		step  int
	}{{"", 1}, {"a1", 1}, {"a1", 2}, {"a2", 1}}
	for i, w := range want {
		if rows[i].Agent != w.agent || rows[i].Step != w.step || rows[i].Turn != 1 {
			t.Fatalf("row %d %+v, want agent %q step %d turn 1", i, rows[i], w.agent, w.step)
		}
	}
	if strings.Contains(rows[1].ReasoningText, key) {
		t.Fatal("agent reasoning stored unmasked")
	}
	if rows[1].PromptTokens == nil || *rows[1].PromptTokens != 40 {
		t.Fatalf("agent tokens %v", rows[1].PromptTokens)
	}
	frames := 0
	for _, e := range sink.snapshot() {
		if _, ok := e.(event.ModelCall); ok {
			frames++
		}
	}
	if frames != 1 {
		t.Fatalf("%d model_call frames, want only the lead's", frames)
	}
	r.endTrajectory()
	if r.agentCallTrace(ctx) != nil {
		t.Fatal("recorder left after the turn")
	}
}
