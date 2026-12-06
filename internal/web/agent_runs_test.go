package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

type laneStep struct{ Agent, Tool, Target, Path string }

// TestReloadShowsTheLiveScoutLanes is the J reload contract: the agent rows a
// reloaded session detail rebuilds from agent_runs name the same agents,
// tools, targets and links as the live tool_started frames of the turn.
func TestReloadShowsTheLiveScoutLanes(t *testing.T) {
	ws := t.TempDir()
	svc := session.NewMemory(session.MemoryOptions{})
	ctx := context.Background()
	id, err := svc.CreateSession(ctx, store.NewSession{Profile: "default", CWD: ws, Mode: "act", Title: "scouts"})
	if err != nil {
		t.Fatal(err)
	}
	calls := map[string][]event.ToolCallBlock{
		"a1": {{ID: "c1", Name: "read_file", Arguments: `{"path":"main.go","start_line":1,"end_line":3}`}, {ID: "c2", Name: "run_shell", Arguments: `{"command":"rm -f main.go"}`}},
		"a2": {{ID: "c1", Name: "list_dir", Arguments: `{"path":"."}`}},
	}
	results := map[string]string{"a1:c1": "package main", "a1:c2": "error: refused: not read-only", "a2:c1": "main.go"}
	started := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

	// Live: the frames the turn streams.
	lt := &liveTurn{id: "turn-1", session: id, workspace: ws, startedAt: started}
	sink := &webSink{turn: lt}
	var live []laneStep
	for _, agent := range []string{"a1", "a2"} {
		sink.Emit(event.ModelCall{Agent: agent, ToolCalls: calls[agent]})
		var transcript []llm.Message
		transcript = append(transcript, llm.Message{Role: llm.RoleUser, Content: "task"})
		assistant := llm.Message{Role: llm.RoleAssistant}
		for _, block := range calls[agent] {
			sink.Emit(event.ToolStarted{Agent: agent, ID: block.ID, Tool: block.Name})
			call := llm.ToolCall{ID: block.ID, Type: "function"}
			call.Function.Name, call.Function.Arguments = block.Name, block.Arguments
			assistant.ToolCalls = append(assistant.ToolCalls, call)
		}
		transcript = append(transcript, assistant)
		for _, block := range calls[agent] {
			transcript = append(transcript, llm.Message{Role: llm.RoleTool, ToolCallID: block.ID, Content: results[agent+":"+block.ID]})
		}
		fin := llm.ToolCall{ID: "fin", Type: "function"}
		fin.Function.Name, fin.Function.Arguments = "finish", `{"summary":"done"}`
		transcript = append(transcript, llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{fin}})
		raw, _ := json.Marshal(transcript)
		ended := started.Add(2 * time.Second)
		if _, err := svc.RecordAgentRun(ctx, id, store.AgentRun{Turn: 1, ToolCallID: "call-scout", Agent: agent, Task: "task",
			Status: event.AgentDone, Model: "main", StartedAt: started, EndedAt: &ended, Summary: "done", Transcript: raw}); err != nil {
			t.Fatal(err)
		}
	}
	lt.mu.Lock()
	for _, f := range lt.frames {
		if f.typ != "tool_started" {
			continue
		}
		var env struct {
			Data struct{ Agent, Tool, Target, Path string } `json:"data"`
		}
		if err := json.Unmarshal(f.data, &env); err != nil {
			t.Fatal(err)
		}
		live = append(live, laneStep(env.Data))
	}
	lt.mu.Unlock()

	// Reload: the session detail.
	srv, err := New(Options{Sessions: svc, CWD: ws, Models: []Model{{Name: "main", Model: "test"}}})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	srv.sessionOne(rec, httptest.NewRequest(http.MethodGet, "/api/sessions/"+id, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status %d: %s", rec.Code, rec.Body.String())
	}
	var detail struct {
		AgentRuns []agentRunJSON `json:"agent_runs"`
		Messages  []any          `json:"messages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	var reload []laneStep
	for _, run := range detail.AgentRuns {
		for _, step := range run.Steps {
			reload = append(reload, laneStep{Agent: run.Agent, Tool: step.Tool, Target: step.Target, Path: step.Path})
		}
	}
	if len(live) != 3 || len(reload) != len(live) {
		t.Fatalf("live %v\nreload %v", live, reload)
	}
	for i := range live {
		if live[i] != reload[i] {
			t.Fatalf("step %d: live %+v, reload %+v", i, live[i], reload[i])
		}
	}
	a1 := detail.AgentRuns[0]
	if a1.Status != event.AgentDone || a1.DurationMS == nil || *a1.DurationMS != 2000 || a1.CallID != "call-scout" {
		t.Fatalf("a1 row %+v", a1)
	}
	if !a1.Steps[0].OK || a1.Steps[1].OK || a1.Steps[1].Result != "error: refused: not read-only" {
		t.Fatalf("a1 step results %+v", a1.Steps)
	}
	// The scout rows never become parent messages.
	if len(detail.Messages) != 0 {
		t.Fatalf("parent messages %v, want none", detail.Messages)
	}
}
