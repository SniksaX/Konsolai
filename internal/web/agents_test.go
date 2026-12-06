package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/trace"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// The sink is what the runner hands its scouts' stop function to.
var _ turn.ScoutStopAttacher = (*webSink)(nil)

// TestScoutFramesKeepAgentsApart covers the v0.8 frame fields: a scout's tool
// frames carry its agent id, two agents reusing one call id get their own
// running rows and arguments, tool_started carries the capped arguments, and
// the live rows carry the server's started_at.
func TestScoutFramesKeepAgentsApart(t *testing.T) {
	ws := t.TempDir()
	lt := &liveTurn{id: "turn-1", session: "session-1", workspace: ws, startedAt: time.Now()}
	sink := &webSink{turn: lt}
	long := `{"path":"` + strings.Repeat("x", maxFrameArguments+100) + `"}`
	sink.Emit(event.AgentStarted{Agent: "a1", CallID: "call-scout", Task: "find main", Model: "main"})
	sink.Emit(event.ModelCall{Agent: "a1", ToolCalls: []event.ToolCallBlock{{ID: "c1", Name: "read_file", Arguments: `{"path":"main.go"}`}}})
	sink.Emit(event.ModelCall{Agent: "a2", ToolCalls: []event.ToolCallBlock{{ID: "c1", Name: "list_dir", Arguments: long}}})
	sink.Emit(event.ToolStarted{Agent: "a1", ID: "c1", Tool: "read_file", Mode: "readonly"})
	sink.Emit(event.ToolStarted{Agent: "a2", ID: "c1", Tool: "list_dir", Mode: "readonly"})
	sink.Emit(event.ToolRejected{Agent: "a1", ID: "c2", Tool: "write_file", Reason: "unknown tool write_file"})
	sink.Emit(event.TextDelta{Text: "hi"})

	running := lt.progress.Load().snapshot()
	if len(running) != 2 || running[0].Agent == running[1].Agent {
		t.Fatalf("running rows %+v, want one per agent", running)
	}
	sink.Emit(event.ToolFinished{Agent: "a1", ID: "c1", Name: "read_file", OK: true})
	if left := lt.progress.Load().snapshot(); len(left) != 1 || left[0].Agent != "a2" {
		t.Fatalf("after a1 finished: %+v", left)
	}

	var started []map[string]any
	lt.mu.Lock()
	frames := append([]frame(nil), lt.frames...)
	lt.mu.Unlock()
	for _, f := range frames {
		if f.typ == "tool_started" {
			started = append(started, frameDataOf(t, f))
		}
	}
	if len(started) != 2 {
		t.Fatalf("%d tool_started frames", len(started))
	}
	if started[0]["agent"] != "a1" || started[0]["arguments"] != `{"path":"main.go"}` || started[0]["started_at"] == "" {
		t.Fatalf("a1 tool_started %v", started[0])
	}
	args, _ := started[1]["arguments"].(string)
	if started[1]["agent"] != "a2" || len(args) != maxFrameArguments {
		t.Fatalf("a2 tool_started agent %v, %d argument bytes want the %d cap", started[1]["agent"], len(args), maxFrameArguments)
	}
	if rejected := frameData(t, lt, "tool_rejected"); rejected["agent"] != "a1" || rejected["started_at"] == nil {
		t.Fatalf("tool_rejected %v", rejected)
	}
	if delta := frameData(t, lt, "text_delta"); delta["started_at"] == nil {
		t.Fatalf("text_delta %v", delta)
	}
	if agentStarted := frameData(t, lt, "agent_started"); agentStarted["agent"] != "a1" || agentStarted["call_id"] != "call-scout" {
		t.Fatalf("agent_started %v", agentStarted)
	}
}

// TestScoutTraceLinesAreRedacted proves a scout's tool lines go through the
// one trace redaction and name the agent, while the main agent's lines keep
// their shape.
func TestScoutTraceLinesAreRedacted(t *testing.T) {
	var buf bytes.Buffer
	logger, err := trace.Open(t.TempDir(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		logger.Close()
		trace.Install(nil)
	})
	secret := "sk-" + strings.Repeat("a", 40)
	traceToolStarted("t1", "/work", event.ToolStarted{Agent: "a1", ID: "c1", Tool: "run_shell", Mode: "readonly",
		Args: "curl -H 'Authorization: Bearer " + secret + "' https://example.test"})
	traceToolFinished("t1", event.ToolFinished{Agent: "a1", ID: "c1", Name: "run_shell", OK: false, Error: "token " + secret})
	traceToolStarted("t1", "/work", event.ToolStarted{ID: "c2", Tool: "read_file", Mode: "readonly", Args: "main.go"})
	out := buf.String()
	if strings.Contains(out, secret) {
		t.Fatalf("a scout trace line leaked a key:\n%s", out)
	}
	if !containsAll(out, "tool started turn=t1 name=run_shell agent=a1") || !containsAll(out, "tool finished turn=t1 name=run_shell agent=a1") {
		t.Fatalf("scout lines miss the agent:\n%s", out)
	}
	for _, line := range splitLines(out) {
		if strings.Contains(line, "call_id=c2") && strings.Contains(line, "agent=") {
			t.Fatalf("main agent line gained an agent key: %s", line)
		}
	}
}

// TestStopAgentRoute stops one scout of a running turn by id: 204 for a
// running scout, 404 for an unknown agent, a malformed id or another turn.
func TestStopAgentRoute(t *testing.T) {
	var mu sync.Mutex
	var stopped []string
	release := make(chan struct{})
	attached := make(chan struct{})
	start := func(ctx context.Context, req TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
		sink.(turn.ScoutStopAttacher).AttachScoutStop(func(agent string) bool {
			if agent != "a1" {
				return false
			}
			mu.Lock()
			stopped = append(stopped, agent)
			mu.Unlock()
			return true
		})
		close(attached)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return turn.Result{}
	}
	_, client, base := newTestServer(t, start)
	out := doJSON(t, client, http.MethodPost, base+"/api/turns", `{"text":"scout it"}`, 201)
	turnID, _ := out["turn_id"].(string)
	select {
	case <-attached:
	case <-time.After(10 * time.Second):
		t.Fatal("the turn never attached its scouts")
	}
	doJSON(t, client, http.MethodPost, base+"/api/turns/"+turnID+"/agents/a1/cancel", ``, http.StatusNoContent)
	doJSON(t, client, http.MethodPost, base+"/api/turns/"+turnID+"/agents/a9/cancel", ``, http.StatusNotFound)
	doJSON(t, client, http.MethodPost, base+"/api/turns/"+turnID+"/agents/../cancel", ``, http.StatusNotFound)
	doJSON(t, client, http.MethodPost, base+"/api/turns/nope/agents/a1/cancel", ``, http.StatusNotFound)
	doJSON(t, client, http.MethodGet, base+"/api/turns/"+turnID+"/agents/a1/cancel", ``, http.StatusMethodNotAllowed)
	close(release)
	mu.Lock()
	defer mu.Unlock()
	if len(stopped) != 1 || stopped[0] != "a1" {
		t.Fatalf("stopped %v, want only a1", stopped)
	}
}

// frameDataOf decodes the data object of one recorded frame.
func frameDataOf(t *testing.T, f frame) map[string]any {
	t.Helper()
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(f.data, &env); err != nil {
		t.Fatal(err)
	}
	return env.Data
}
