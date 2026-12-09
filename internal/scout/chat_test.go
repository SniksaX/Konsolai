package scout

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// testClient builds the fresh client a turn gives each scout.
func testClient(url string) *llm.Client {
	c := llm.New(url, "test")
	c.PinContext(32768)
	c.SetRetry(0, time.Millisecond)
	return c
}

// TestAgentChatResumesFinishedAgent pins the finished-agent path: the queued
// message continues the stored transcript, the frames keep the same agent id,
// and the callback receives the merged transcript for agent_runs.
func TestAgentChatResumesFinishedAgent(t *testing.T) {
	p := newProject(t)
	sink := &liveSink{live: true}
	var followUp string
	fake, url := newFakeModel(t, func(in turnOf) llm.Message {
		if strings.Contains(in.Body, "follow up") {
			followUp = "follow up"
			return finish("tests pass")
		}
		if strings.Contains(in.Body, "find main") {
			return finish("main is in main.go")
		}
		return finish("ok")
	})
	cfg := baseConfig(p, url)
	cfg.Sink = sink
	first := Run(context.Background(), cfg)
	if first.Status != event.AgentDone {
		t.Fatalf("first run %s: %s", first.Status, first.Err)
	}
	turn := NewTurn(cfg, func() (*llm.Client, error) { return testClient(url), nil }, 2)
	turn.SetNames(NewAgentNames())
	turn.SetContext(context.Background())
	turn.begin("a1", func() {}, first)
	turn.end(first)

	resumed := make(chan Result, 1)
	turn.SetResumeCallback(func(r Result) { resumed <- r })
	if err := turn.Send("a1", "follow up"); err != nil {
		t.Fatalf("send: %v", err)
	}
	var got Result
	select {
	case got = <-resumed:
	case <-time.After(10 * time.Second):
		t.Fatal("resumed conversation never finished")
	}
	if followUp != "follow up" {
		t.Fatalf("the model never got the follow-up message (task %q) status=%s err=%s calls=%d bodies=%q", followUp, got.Status, got.Err, fake.Calls(), fake.bodies)
	}
	if got.Status != event.AgentDone || got.Summary != "tests pass" {
		t.Fatalf("resumed result %s %q %q", got.Status, got.Summary, got.Err)
	}
	if len(got.Transcript) <= len(first.Transcript) {
		t.Fatalf("the transcript was not extended: %d then %d", len(first.Transcript), len(got.Transcript))
	}
	if !transcriptHas(got.Transcript, llm.RoleUser, "follow up") {
		t.Fatalf("the follow-up message is not in the merged transcript: %s", transcriptText(got))
	}
	if !transcriptHas(got.Transcript, llm.RoleUser, "find main") {
		t.Fatalf("the stored transcript was not replayed: %s", transcriptText(got))
	}
	if got.TokensIn <= first.TokensIn {
		t.Fatalf("tokens were not accumulated: %d then %d", first.TokensIn, got.TokensIn)
	}
	var started, ended bool
	for _, e := range sink.Events() {
		switch frame := e.(type) {
		case event.AgentStarted:
			started = started || frame.Agent == "a1"
		case event.AgentEnded:
			ended = ended || frame.Agent == "a1"
		}
	}
	if !started || !ended {
		t.Fatalf("the resumed frames lost the agent id: %+v", sink.Events())
	}
}

func transcriptHas(msgs []llm.Message, role llm.Role, text string) bool {
	for _, m := range msgs {
		if m.Role == role && strings.Contains(m.Content, text) {
			return true
		}
	}
	return false
}

// TestAgentChatQueuesForRunningAgent proves the running-agent path: the message
// is queued while the model call is in flight and delivered at the next step
// boundary (the model request then carries it).
func TestAgentChatQueuesForRunningAgent(t *testing.T) {
	p := newProject(t)
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	var sawFollowUp bool
	_, url := newFakeModel(t, func(in turnOf) llm.Message {
		// First model call: hold it so the route queues a message while running.
		once.Do(func() { close(started); <-release })
		if strings.Contains(in.Body, "check the tests too") {
			sawFollowUp = true
		}
		if len(in.Tools) > 0 {
			return finish("done")
		}
		return toolCalls(call("r1", "read_file", map[string]string{"path": "main.go"}))
	})
	cfg := baseConfig(p, url)
	turn := NewTurn(cfg, func() (*llm.Client, error) { return testClient(url), nil }, 2)
	turn.SetNames(NewAgentNames())
	turn.SetContext(context.Background())
	action, err := turn.Tool().Prepare(`{"tasks":["find main"]}`)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = action.Run(context.Background())
	}()
	<-started
	if err := turn.Send("a1", "check the tests too"); err != nil {
		t.Fatalf("queued send: %v", err)
	}
	turn.mu.Lock()
	queued := len(turn.inbox["a1"])
	turn.mu.Unlock()
	if queued != 1 {
		t.Fatalf("%d queued messages while running, want 1", queued)
	}
	close(release)
	<-done
	if !sawFollowUp {
		t.Fatal("the queued message never reached the model at a step boundary")
	}
}

// TestAgentChatErrors pins the 4xx shapes: empty text, an agent this turn never
// started, and a finished agent whose budget is spent.
func TestAgentChatErrors(t *testing.T) {
	p := newProject(t)
	_, url := newFakeModel(t, func(turnOf) llm.Message { return finish("found main") })
	cfg := baseConfig(p, url)
	turn := NewTurn(cfg, func() (*llm.Client, error) { return testClient(url), nil }, 2)
	if err := turn.Send("a1", "  "); err != ErrEmptyMessage {
		t.Fatalf("empty message: %v", err)
	}
	if err := turn.Send("a9", "hello"); err != ErrNoAgent {
		t.Fatalf("unknown agent: %v", err)
	}
	first := Run(context.Background(), cfg)
	turn.begin("a1", func() {}, first)
	turn.end(first)
	turn.base.Budget = 1 // already spent by the first run
	if err := turn.Send("a1", "again"); err != ErrBudgetExhausted {
		t.Fatalf("budget: %v", err)
	}
}

// TestAgentChatQueueIsConcurrencySafe exercises the queue from many callers
// while the poller drains it; the race detector and the final count agree.
func TestAgentChatQueueIsConcurrencySafe(t *testing.T) {
	cfg := Config{ID: "a1"}
	turn := NewTurn(cfg, func() (*llm.Client, error) { return nil, nil }, 2)
	turn.begin("a1", func() {}, Result{ID: "a1"})
	const senders, each = 8, 32
	var wg sync.WaitGroup
	for i := 0; i < senders; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < each; j++ {
				if err := turn.Send("a1", "m"); err != nil {
					t.Errorf("send: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
	turn.mu.Lock()
	total := len(turn.inbox["a1"])
	turn.mu.Unlock()
	if total != senders*each {
		t.Fatalf("%d queued messages, want %d", total, senders*each)
	}
}
