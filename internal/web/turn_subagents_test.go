package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// The choice of the page reaches the turn. Any other value starts nothing.
func TestTurnRequestSubAgents(t *testing.T) {
	got := make(chan string, 4)
	_, client, base := newTestServer(t, func(_ context.Context, req TurnRequest, _ event.Sink, _ interaction.Interactor) turn.Result {
		got <- req.SubAgents
		return turn.Result{}
	})
	for body, want := range map[string]string{`{"text":"hi","sub_agents":"on"}`: "on", `{"text":"hi"}`: ""} {
		doJSON(t, client, http.MethodPost, base+"/api/turns", body, http.StatusCreated)
		select {
		case mode := <-got:
			if mode != want {
				t.Errorf("%s: %q", body, mode)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the turn never started")
		}
	}
	doJSON(t, client, http.MethodPost, base+"/api/turns", `{"text":"hi","sub_agents":"many"}`, http.StatusBadRequest)
	select {
	case mode := <-got:
		t.Fatalf("a refused value started a turn (%q)", mode)
	case <-time.After(200 * time.Millisecond):
	}
}

// Every turn numbers its agents from a1, so a reloaded page finds the call of a
// run by the agent and the time. A run from before has no reason.
func TestReloadSaysWhyThereWereSubAgents(t *testing.T) {
	ctx := context.Background()
	svc := session.NewMemory(session.MemoryOptions{})
	id, err := svc.CreateSession(ctx, store.NewSession{Profile: "default", CWD: t.TempDir(), Mode: "act", Title: "why"})
	if err != nil {
		t.Fatal(err)
	}
	const auto = "Auto: this project has more than 100,000 tokens of code"
	start := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for i, meta := range []string{"", "a1 started (" + auto + ")", "a1 started (On)"} {
		at := start.Add(time.Duration(i) * time.Minute)
		if err := svc.RecordAction(ctx, store.ActionIn{SessionID: id, Tool: "agent_spawn", Kind: "read_only", Decision: "auto", Meta: meta, StartedAt: at}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RecordAgentRun(ctx, id, store.AgentRun{Turn: i + 1, Agent: "a1", Task: "look", Status: event.AgentDone, StartedAt: at.Add(time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	srv, err := New(Options{Sessions: svc, CWD: t.TempDir(), Models: []Model{{Name: "main", Model: "test"}}})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	srv.sessionOne(rec, httptest.NewRequest(http.MethodGet, "/api/sessions/"+id, nil))
	var detail struct {
		AgentRuns []agentRunJSON `json:"agent_runs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil || len(detail.AgentRuns) != 3 {
		t.Fatalf("detail %s: %v", rec.Body, err)
	}
	for i, want := range []string{"", auto, "On"} {
		if got := detail.AgentRuns[i].Why; got != want {
			t.Errorf("run %d: %q, want %q", i+1, got, want)
		}
	}
}
