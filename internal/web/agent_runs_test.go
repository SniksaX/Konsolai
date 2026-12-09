package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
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

// ---- WEB-33 agents-3b B: the session detail carries the stored transcript ----

// detailRun is the session-detail agent_runs row subset these tests read.
type detailRun struct {
	Agent      string        `json:"agent"`
	Summary    string        `json:"summary"`
	Steps      []any         `json:"steps"`
	Transcript []llm.Message `json:"transcript"`
}

func agentTranscriptDetail(t *testing.T, svc *session.Memory, sessionID string) map[string]json.RawMessage {
	t.Helper()
	srv, err := New(Options{Sessions: svc, CWD: t.TempDir(), Models: []Model{{Name: "main", Model: "test"}}})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	srv.sessionOne(rec, httptest.NewRequest(http.MethodGet, "/api/sessions/"+sessionID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status %d: %s", rec.Code, rec.Body.String())
	}
	var detail map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	return detail
}

func agentTranscriptSession(t *testing.T) (*session.Memory, string) {
	t.Helper()
	svc := session.NewMemory(session.MemoryOptions{})
	id, err := svc.CreateSession(context.Background(), store.NewSession{Profile: "default", CWD: t.TempDir(), Mode: "act", Title: "scouts"})
	if err != nil {
		t.Fatal(err)
	}
	return svc, id
}

// TestSessionDetailCarriesTheAgentTranscript is the WEB-33 agents-3b B contract:
// a reloaded session detail sends the stored masked transcript, so the page's
// stored agent view rebuilds the same Work rows instead of the reduced steps.
func TestSessionDetailCarriesTheAgentTranscript(t *testing.T) {
	svc, id := agentTranscriptSession(t)
	started := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	ended := started.Add(1500 * time.Millisecond)
	callArgs, err := json.Marshal(map[string]any{
		"path":        "src/a.ts",
		"description": "Read the retry helper",
		"token":       "sk-" + strings.Repeat("A", 24),
	})
	if err != nil {
		t.Fatal(err)
	}
	transcript := []llm.Message{
		{Role: llm.RoleUser, Content: "scan the repo"},
		{Role: llm.RoleAssistant, Content: "I will inspect the retry helper",
			ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "read_file", Arguments: string(callArgs)}}}},
		{Role: llm.RoleTool, ToolCallID: "c1", Content: "package a\nmasked note: [REDACTED:sk]"},
		{Role: llm.RoleAssistant, Content: "src/a.ts has the helper"},
	}
	raw, err := json.Marshal(transcript)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecordAgentRun(context.Background(), id, store.AgentRun{
		Turn: 1, ToolCallID: "call-scout", Agent: "a1", Task: "scan the repo", Status: event.AgentDone,
		Model: "main", StartedAt: started, EndedAt: &ended, Summary: "done", Transcript: raw,
	}); err != nil {
		t.Fatal(err)
	}

	detail := agentTranscriptDetail(t, svc, id)
	payload, ok := detail["agent_runs"]
	if !ok {
		t.Fatalf("session detail has no agent_runs: %v", detail)
	}
	var runs []map[string]json.RawMessage
	if err := json.Unmarshal(payload, &runs); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("%d runs, want 1", len(runs))
	}
	rawTranscript, ok := runs[0]["transcript"]
	if !ok {
		t.Fatalf("the agent run has no transcript field: %s", payload)
	}
	var got []llm.Message
	if err := json.Unmarshal(rawTranscript, &got); err != nil {
		t.Fatalf("transcript is not the message array: %v (%s)", err, rawTranscript)
	}
	if len(got) != len(transcript) {
		t.Fatalf("%d transcript messages, want %d", len(got), len(transcript))
	}
	if got[0].Role != llm.RoleUser || got[0].Content != "scan the repo" {
		t.Fatalf("first message %+v", got[0])
	}
	if len(got[1].ToolCalls) != 1 || got[1].ToolCalls[0].Function.Name != "read_file" {
		t.Fatalf("tool call %+v", got[1].ToolCalls)
	}
	if !strings.Contains(got[1].ToolCalls[0].Function.Arguments, `"description":"Read the retry helper"`) {
		t.Fatalf("the arguments lost the description: %s", got[1].ToolCalls[0].Function.Arguments)
	}
	if got[2].ToolCallID != "c1" || !strings.Contains(got[2].Content, "[REDACTED:sk]") {
		t.Fatalf("tool result %+v", got[2])
	}
	// Masked content stays masked and a stored secret never reaches the page.
	if !strings.Contains(string(rawTranscript), "masked note: [REDACTED:sk]") {
		t.Fatalf("the already masked text changed: %s", rawTranscript)
	}
	if strings.Contains(string(rawTranscript), "sk-"+strings.Repeat("A", 24)) {
		t.Fatalf("the transcript leaks the stored secret: %s", rawTranscript)
	}
	if strings.Contains(string(rawTranscript), "sk-AAAA") {
		t.Fatalf("the transcript leaks a key-shaped fragment: %s", rawTranscript)
	}
	if got[2].Content != "package a\nmasked note: [REDACTED:sk]" {
		t.Fatalf("short tool content changed: %q", got[2].Content)
	}
	if last := got[len(got)-1]; last.Content != "src/a.ts has the helper" {
		t.Fatalf("the final report is missing: %+v", last)
	}
}

// TestSessionDetailOmitsAnEmptyAgentTranscript keeps old rows byte-compatible:
// a run recorded before transcripts (or with none) carries no transcript key.
func TestSessionDetailOmitsAnEmptyAgentTranscript(t *testing.T) {
	svc, id := agentTranscriptSession(t)
	started := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	if _, err := svc.RecordAgentRun(context.Background(), id, store.AgentRun{
		Turn: 1, ToolCallID: "call-scout", Agent: "a1", Task: "scan the repo", Status: event.AgentDone,
		Model: "main", StartedAt: started, Summary: "done",
	}); err != nil {
		t.Fatal(err)
	}
	detail := agentTranscriptDetail(t, svc, id)
	var runs []map[string]json.RawMessage
	if err := json.Unmarshal(detail["agent_runs"], &runs); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("%d runs, want 1", len(runs))
	}
	if _, ok := runs[0]["transcript"]; ok {
		t.Fatalf("an empty transcript must be omitted: %v", runs[0])
	}
}

// TestSessionDetailBoundsAHugeAgentTranscript keeps the detail response bounded
// with the existing page caps: the newest messages, capped bodies and capped
// tool arguments.
func TestSessionDetailBoundsAHugeAgentTranscript(t *testing.T) {
	svc, id := agentTranscriptSession(t)
	started := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	big := strings.Repeat("x", ToolContentCap*3)
	var transcript []llm.Message
	for index := 0; index < DefaultMessagePage+50; index++ {
		transcript = append(transcript, llm.Message{Role: llm.RoleUser, Content: "message " + strconv.Itoa(index) + " " + big})
	}
	raw, err := json.Marshal(transcript)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecordAgentRun(context.Background(), id, store.AgentRun{
		Turn: 1, ToolCallID: "call-scout", Agent: "a1", Task: "scan the repo", Status: event.AgentDone,
		Model: "main", StartedAt: started, Summary: "done", Transcript: raw,
	}); err != nil {
		t.Fatal(err)
	}
	detail := agentTranscriptDetail(t, svc, id)
	var runs []map[string]json.RawMessage
	if err := json.Unmarshal(detail["agent_runs"], &runs); err != nil {
		t.Fatal(err)
	}
	payload, ok := runs[0]["transcript"]
	if !ok {
		t.Fatal("the bounded transcript is missing")
	}
	if len(payload) > 256<<10 {
		t.Fatalf("the transcript is not bounded: %d bytes", len(payload))
	}
	var got []llm.Message
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) > DefaultMessagePage {
		t.Fatalf("%d messages, want at most %d", len(got), DefaultMessagePage)
	}
	if len(got) == 0 {
		t.Fatal("the bounded transcript is empty")
	}
	if want := "message " + strconv.Itoa(DefaultMessagePage+50-1) + " "; !strings.Contains(got[len(got)-1].Content, want) {
		t.Fatalf("the newest message is missing: %q", got[len(got)-1].Content)
	}
	firstIndex, err := strconv.Atoi(strings.Fields(got[0].Content)[1])
	if err != nil || firstIndex <= 50 {
		t.Fatalf("the oldest kept message is wrong: %q", got[0].Content[:min(len(got[0].Content), 40)])
	}
	if !strings.Contains(got[0].Content, "[content truncated:") {
		t.Fatalf("an oversized body is not capped: %q", got[0].Content[:min(len(got[0].Content), 120)])
	}
}
