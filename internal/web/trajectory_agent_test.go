package web

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
)

// TestTrajectoryAgentEvents (v0.9.0): a scout's stored model call never joins
// the lead's (turn, step); it is its own ASSISTANT event carrying the agent,
// each of its tool calls is a TOOL event carrying the agent with the result
// from the scout's transcript, and both sit at the end of their turn, before
// the next user message. Lead events carry no agent field.
func TestTrajectoryAgentEvents(t *testing.T) {
	at := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	msgs := []store.Message{
		{Seq: 1, Role: "user", Content: "scan the repo"},
		{Seq: 2, Role: "assistant", Content: "done scanning"},
		{Seq: 3, Role: "user", Content: "thanks"},
	}
	block := `[{"id":"s1","name":"read_file","arguments":"{\"path\":\"go.mod\"}"}]`
	calls := []store.LLMCall{
		{Seq: 1, Turn: 1, Step: 1, Model: "lead-model", StartedAt: at, DurationMS: 900},
		{Seq: 2, Turn: 1, Step: 1, Model: "scout-model", StartedAt: at.Add(time.Second), DurationMS: 400,
			ToolCalls: []byte(block), Agent: "a1"},
	}
	transcript, _ := json.Marshal([]llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "s1", Function: llm.FunctionCall{Name: "read_file", Arguments: `{"path":"go.mod"}`}}}},
		{Role: llm.RoleTool, ToolCallID: "s1", Content: "module example"},
	})
	runs := []store.AgentRun{{Turn: 1, Agent: "a1", Name: "repo-scan", Transcript: transcript}}
	events := withAgentEvents(buildTrajectoryAt(msgs, nil, calls, "/work/app"), calls, runs, "/work/app")
	var ids []string
	for _, ev := range events {
		ids = append(ids, ev.ID+":"+ev.Kind+":"+ev.Agent)
	}
	want := "m1:USER:,m2:ASSISTANT:,c2:ASSISTANT:a1,c2t1:TOOL:a1,m3:USER:"
	if strings.Join(ids, ",") != want {
		t.Fatalf("events %v, want %s", ids, want)
	}
	if events[1].Timing == nil || events[1].Timing.DurationMS != 900 {
		t.Fatalf("lead step joined the wrong call: %+v", events[1].Timing)
	}
	tool := events[3]
	if tool.Result == nil || *tool.Result != "module example" || tool.Schema != "read_file" || tool.Turn != 1 {
		t.Fatalf("agent tool event %+v", tool)
	}
	raw, _ := json.Marshal(events[1])
	if strings.Contains(string(raw), `"agent"`) {
		t.Fatalf("lead event carries an agent field: %s", raw)
	}
	raw, _ = json.Marshal(events[2])
	if !strings.Contains(string(raw), `"agent":"a1"`) {
		t.Fatalf("agent event %s", raw)
	}
}
