package scout

import (
	"context"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestSinkForwardsReasoningWithAgent: a scout's reasoning frame reaches a live
// parent tagged with the scout id (v0.9.0), like its tool and model frames, and
// a parent that does not want live frames still gets nothing.
func TestSinkForwardsReasoningWithAgent(t *testing.T) {
	parent := &liveSink{live: true}
	s := newSink(parent, "a3")
	s.Emit(event.ReasoningDelta{Delta: "looking at the loader"})
	got := parent.Events()
	if len(got) != 1 {
		t.Fatalf("events %+v", got)
	}
	r, ok := got[0].(event.ReasoningDelta)
	if !ok || r.Agent != "a3" || r.Delta != "looking at the loader" {
		t.Fatalf("reasoning %+v", got[0])
	}
	quiet := &liveSink{}
	newSink(quiet, "a4").Emit(event.ReasoningDelta{Delta: "x"})
	if len(quiet.Events()) != 0 {
		t.Fatalf("a non-live parent got %+v", quiet.Events())
	}
}

// TestRunReportsEffortAndAgentCalls: agent_started carries the scout's effort,
// and every completed model call of the scout reaches CallTrace with the
// scout id, so the turn can store it in llm_calls with the agent column.
func TestRunReportsEffortAndAgentCalls(t *testing.T) {
	p := newProject(t)
	_, url := newFakeModel(t, func(in turnOf) llm.Message { return finish("done") })
	sink := &liveSink{live: true}
	cfg := baseConfig(p, url)
	cfg.ID, cfg.Sink, cfg.Effort = "a2", sink, "max"
	var mu sync.Mutex
	var agents []string
	cfg.CallTrace = func(agent string, _ llm.CallTrace) {
		mu.Lock()
		agents = append(agents, agent)
		mu.Unlock()
	}
	if r := Run(context.Background(), cfg); r.Err != "" {
		t.Fatalf("run %+v", r)
	}
	var started *event.AgentStarted
	for _, e := range sink.Events() {
		if s, ok := e.(event.AgentStarted); ok {
			started = &s
		}
	}
	if started == nil || started.Effort != "max" || started.Agent != "a2" {
		t.Fatalf("agent_started %+v", started)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(agents) == 0 {
		t.Fatal("no call reached CallTrace")
	}
	for _, a := range agents {
		if a != "a2" {
			t.Fatalf("call agent %q", a)
		}
	}
}
