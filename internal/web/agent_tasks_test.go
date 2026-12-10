package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// TestSessionDetailCarriesAgentTasks pins the group 4 session-detail board: a
// session with tasks returns every additive field the page task board expects,
// and an old session without tasks returns an empty array.
func TestSessionDetailCarriesAgentTasks(t *testing.T) {
	ctx := context.Background()
	mem := session.NewMemory(session.MemoryOptions{})
	id, err := mem.CreateSession(ctx, store.NewSession{Profile: "p", CWD: t.TempDir(), Mode: "act", Model: "m", Title: "lead"})
	if err != nil {
		t.Fatal(err)
	}
	ended := time.Now()
	runID, err := mem.RecordAgentRun(ctx, id, store.AgentRun{
		Turn: 1, Agent: "a1", Task: "find main", Status: "done", Model: "m",
		StartedAt: time.Now(), EndedAt: &ended, TokensIn: 100, TokensOut: 20, Summary: "found",
	})
	if err != nil {
		t.Fatal(err)
	}
	recorder, ok := interface{}(mem).(interface {
		RecordAgentTask(context.Context, string, store.AgentTask) (int64, error)
	})
	if !ok {
		t.Fatal("memory session lacks RecordAgentTask")
	}
	if _, err := recorder.RecordAgentTask(ctx, id, store.AgentTask{
		Turn: 1, Key: "t1", Title: "map the project", Brief: "find the entry point",
		Owner: "a1", Effort: "medium", Acceptance: "paths and lines", Status: "done",
		Targets: []byte(`["main.go","internal"]`), DependsOn: []byte(`["t0"]`), AgentRunID: &runID,
	}); err != nil {
		t.Fatal(err)
	}

	s := &Server{opts: Options{Sessions: mem, Profile: "p"}, maxTurns: 2}
	r := httptest.NewRequest(http.MethodGet, "/api/sessions/"+id, nil)
	w := httptest.NewRecorder()
	s.sessionOne(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	var detail struct {
		AgentTasks []agentTaskJSON `json:"agent_tasks"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.AgentTasks) != 1 {
		t.Fatalf("agent_tasks %+v", detail.AgentTasks)
	}
	task := detail.AgentTasks[0]
	if task.Key != "t1" || task.Title != "map the project" || task.Owner != "a1" || task.Effort != "medium" ||
		task.Status != "done" || task.Acceptance != "paths and lines" || task.Tokens != 120 ||
		len(task.Targets) != 2 || len(task.DependsOn) != 1 || task.AgentRunID == nil || *task.AgentRunID != runID {
		t.Fatalf("task row %+v", task)
	}

	// An old session with no tasks still answers with an empty board.
	oldID, err := mem.CreateSession(ctx, store.NewSession{Profile: "p", CWD: t.TempDir(), Mode: "act", Model: "m", Title: "old"})
	if err != nil {
		t.Fatal(err)
	}
	r = httptest.NewRequest(http.MethodGet, "/api/sessions/"+oldID, nil)
	w = httptest.NewRecorder()
	s.sessionOne(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("old session status %d", w.Code)
	}
	var old struct {
		AgentTasks []agentTaskJSON `json:"agent_tasks"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &old); err != nil {
		t.Fatal(err)
	}
	if len(old.AgentTasks) != 0 {
		t.Fatalf("old session board %+v", old.AgentTasks)
	}
}
