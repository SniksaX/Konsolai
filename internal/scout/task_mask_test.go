package scout

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// plantedTask is a task with a fake key and a fake database URL password,
// built at run time so no key literal sits in the source.
func plantedTask() (task, key, password string) {
	key = "sk-" + strings.Repeat("Q7", 20)
	password = "qaFake" + "Passw0rd"
	return "check where " + key + " and postgres://qauser:" + password + "@db.example.test:5432/app are used", key, password
}

// TestScoutTaskIsMaskedOutsideTheModel: the scout's model still gets the task
// as written, but the agent_started frame, the result (stored and listed by
// /agents) and the running scout list carry it masked.
func TestScoutTaskIsMaskedOutsideTheModel(t *testing.T) {
	p := newProject(t)
	task, key, password := plantedTask()
	leaks := func(where, text string) {
		t.Helper()
		if strings.Contains(text, key) || strings.Contains(text, password) {
			t.Errorf("%s carries the planted secret: %q", where, text)
		}
		if !strings.Contains(text, "check where") || !strings.Contains(text, "are used") {
			t.Errorf("%s lost the task text: %q", where, text)
		}
	}

	seen := make(chan string, 1)
	_, url := newFakeModel(t, func(in turnOf) llm.Message {
		select {
		case seen <- in.Task:
		default:
		}
		return finish("done")
	})
	cfg := baseConfig(p, url)
	cfg.Task = task
	sink := &liveSink{live: true}
	cfg.Sink = sink
	res := Run(context.Background(), cfg)
	if got := <-seen; got != task {
		t.Fatalf("the scout model got %q, want the task as written", got)
	}
	leaks("Result.Task", res.Task)
	started := 0
	for _, e := range sink.Events() {
		if s, ok := e.(event.AgentStarted); ok {
			started++
			leaks("agent_started", s.Task)
		}
	}
	if started != 1 {
		t.Fatalf("%d agent_started frames, want 1", started)
	}

	// Through the tool: the running list and the turn's results.
	f, url2 := newFakeModel(t, func(turnOf) llm.Message { return finish("done") })
	entered := make(chan struct{}, 1)
	f.block = func(turnOf) bool {
		select {
		case entered <- struct{}{}:
		default:
		}
		return true
	}
	turn := newTestTurn(t, p, url2, 3)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		runTool(t, ctx, turn, "c1", task)
	}()
	<-entered
	running := turn.Running()
	if len(running) != 1 {
		t.Fatalf("running %+v, want one scout", running)
	}
	leaks("running scout", running[0].Task)
	cancel()
	<-done
	results := turn.Results()
	if len(results) != 1 {
		t.Fatalf("results %+v, want one", results)
	}
	leaks("turn result", results[0].Task)
}
