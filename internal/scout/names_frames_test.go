package scout

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestAgentFramesCarryName: agent_started carries the default name from the
// task, a rename while the scout runs shows on agent_ended and in the rows,
// and the id stays the key.
func TestAgentFramesCarryName(t *testing.T) {
	p := newProject(t)
	f, url := newFakeModel(t, func(in turnOf) llm.Message { return finish("done") })
	entered, release := make(chan struct{}), make(chan struct{})
	f.block = func(turnOf) bool {
		entered <- struct{}{}
		<-release
		return false
	}
	sink := &liveSink{live: true}
	base := baseConfig(p, url)
	parent := base.Client
	base.Client, base.Sink = nil, sink
	turn := NewTurn(base, func() (*llm.Client, error) { return parent.Child(), nil }, 1)
	names := NewAgentNames()
	turn.SetNames(names)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runTool(t, context.Background(), turn, "c1", "find where the config loader reads yaml")
	}()
	<-entered
	if run := turn.Running(); len(run) != 1 || run[0].ID != "a1" || run[0].Name != "config-loader-reads" {
		t.Fatalf("running %+v", run)
	}
	if _, err := names.Rename("a1", "loader"); err != nil {
		t.Fatal(err)
	}
	if run := turn.Running(); run[0].Name != "loader" {
		t.Fatalf("running name %q after rename", run[0].Name)
	}
	close(release)
	<-done
	var started, ended int
	for _, e := range sink.Events() {
		switch ev := e.(type) {
		case event.AgentStarted:
			started++
			if ev.Agent != "a1" || ev.Name != "config-loader-reads" {
				t.Fatalf("agent_started %+v", ev)
			}
		case event.AgentEnded:
			ended++
			if ev.Agent != "a1" || ev.Name != "loader" {
				t.Fatalf("agent_ended %+v", ev)
			}
		}
	}
	if started != 1 || ended != 1 {
		t.Fatalf("started %d ended %d", started, ended)
	}
	if res := turn.Results(); len(res) != 1 || res[0].Name != "loader" {
		t.Fatalf("results %+v", res)
	}
}

// Without a name set (a bare Run) the frames carry no name.
func TestAgentFramesWithoutNames(t *testing.T) {
	p := newProject(t)
	_, url := newFakeModel(t, func(in turnOf) llm.Message { return finish("done") })
	sink := &liveSink{live: true}
	cfg := baseConfig(p, url)
	cfg.Sink = sink
	Run(context.Background(), cfg)
	for _, e := range sink.Events() {
		switch ev := e.(type) {
		case event.AgentStarted:
			if ev.Name != "" {
				t.Fatalf("agent_started name %q", ev.Name)
			}
		case event.AgentEnded:
			if ev.Name != "" {
				t.Fatalf("agent_ended name %q", ev.Name)
			}
		}
	}
}
