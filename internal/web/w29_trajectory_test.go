package web_test

// WEB-29 T1: the extended trajectory must carry every provider call as one
// ASSISTANT event (lane model, tokens/timing/start/duration when recorded),
// every tool call as exactly ONE TOOL event (summary = tool + short args,
// result/result_preview = output, output lines never separate events), no event
// cap presented as complete (total_count), and stable unique event ids.
//
// The reproduction is a real stored Postgres session: one build turn with a
// list_dir + propose_plan + write_file + finish sequence, driven through the
// production web chain with a scripted provider.

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// w29Event is the extended trajectory event as the page sees it.
type w29Event struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	Lane       string  `json:"lane"`
	Summary    string  `json:"summary"`
	Detail     string  `json:"detail"`
	Start      *string `json:"start"`
	DurationMS *int64  `json:"duration_ms"`
	Tokens     *struct {
		Prompt     *int `json:"prompt"`
		Completion *int `json:"completion"`
		Reasoning  *int `json:"reasoning"`
	} `json:"tokens"`
	Result        *string `json:"result"`
	ResultPreview string  `json:"result_preview"`
	Schema        string  `json:"schema"`
	Timing        *struct {
		StartedAt  string `json:"started_at"`
		DurationMS int64  `json:"duration_ms"`
	} `json:"timing"`
	ToolCalls []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"tool_calls"`
}

type w29Body struct {
	Events     []w29Event `json:"events"`
	TotalCount int        `json:"total_count"`
}

func (a *postgresIsolatedWeb) w29Trajectory(sessionID string) w29Body {
	a.t.Helper()
	status, raw := a.getRaw("/api/sessions/" + sessionID + "/trajectory")
	if status != http.StatusOK {
		a.t.Fatalf("GET trajectory: status %d body %s", status, raw)
	}
	var body w29Body
	if err := json.Unmarshal(raw, &body); err != nil {
		a.t.Fatalf("decode trajectory: %v (%s)", err, raw)
	}
	return body
}

// w29StoredToolTurn drives the real S1 build sequence and returns the stored
// session's trajectory.
func w29StoredToolTurn(t *testing.T) (*postgresIsolatedWeb, string, w29Body) {
	t.Helper()
	server := startPostgresS1Server(t, buildDecision,
		approvalToolCall("l1", "list_dir", map[string]any{"path": "."}),
		approvalPlan("write the notes", []string{"notes.md"}, nil),
		approvalToolCall("w1", "write_file", map[string]any{"path": "notes.md", "content": "hello"}),
		testsupport.FinishCall(),
	)
	turnID, sessionID := e2eBrowserTurn(t, server.approvalServer, "write the notes", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	_, questionFrame := stream.collectUntilQuestion()
	server.answerQuestion(turnID, questionFrame.question(t).QuestionID, "approve")
	stream.collectUntilClosed()
	return server, sessionID, server.w29Trajectory(sessionID)
}

func TestW29StoredToolTurnTrajectory(t *testing.T) {
	server, sessionID, body := w29StoredToolTurn(t)
	events := body.Events
	if len(events) == 0 {
		t.Fatal("stored trajectory is empty")
	}
	if body.TotalCount != len(events) {
		t.Fatalf("total_count %d != returned events %d (a cut-off list must not look complete)", body.TotalCount, len(events))
	}
	ctx := context.Background()
	calls, err := server.service.ListLLMCalls(ctx, sessionID)
	if err != nil {
		t.Fatalf("list llm calls: %v", err)
	}
	actions, err := server.service.ListActions(ctx, sessionID)
	if err != nil {
		t.Fatalf("list actions: %v", err)
	}
	// The row about the turn itself is no tool call.
	actions = store.WithoutFlow(actions)

	// Every provider call is exactly one ASSISTANT/model event with timing.
	var modelEvents []w29Event
	for _, ev := range events {
		if ev.Kind == "ASSISTANT" && ev.Lane == "model" && ev.Timing != nil {
			modelEvents = append(modelEvents, ev)
		}
	}
	if len(modelEvents) != len(calls) {
		t.Fatalf("model events %d, recorded provider calls %d (one event per call)", len(modelEvents), len(calls))
	}
	for i, ev := range modelEvents {
		if strings.TrimSpace(ev.Summary) == "" {
			t.Fatalf("model event %d (%s) has an empty summary; the page drops empty events", i, ev.ID)
		}
		// A tool-call-only assistant event must show the recorded call names,
		// never invented text.
		if len(ev.ToolCalls) > 0 {
			names := make([]string, 0, len(ev.ToolCalls))
			for _, call := range ev.ToolCalls {
				names = append(names, call.Name)
			}
			if want := "calls " + strings.Join(names, ", "); ev.Summary != want {
				t.Fatalf("model event %d summary %q, want the recorded call names %q", i, ev.Summary, want)
			}
		}
		if ev.Start == nil || ev.DurationMS == nil {
			t.Fatalf("model event %d (%s) start/duration null, want recorded: %+v", i, ev.ID, ev)
		}
		if ev.Tokens == nil || ev.Tokens.Prompt == nil || ev.Tokens.Completion == nil {
			t.Fatalf("model event %d (%s) tokens incomplete: %+v", i, ev.ID, ev.Tokens)
		}
	}

	// Every tool call is exactly one TOOL event; no duplicate from the stored
	// tool message, and the result is attached to that one event.
	toolEvents := make([]w29Event, 0, len(events))
	for _, ev := range events {
		if ev.Kind == "TOOL" {
			toolEvents = append(toolEvents, ev)
		}
	}
	if len(toolEvents) != len(actions) {
		t.Fatalf("tool events %d, recorded tool calls %d (one event per call): %v", len(toolEvents), len(actions), w29Summaries(toolEvents))
	}
	var listDir []w29Event
	for _, ev := range toolEvents {
		if ev.Schema == "list_dir" || strings.Contains(ev.Summary, "list_dir") {
			listDir = append(listDir, ev)
		}
	}
	if len(listDir) != 1 {
		t.Fatalf("list_dir tool rows %d, want exactly one (the stored result must not be a second event): %v", len(listDir), w29Summaries(listDir))
	}
	if listDir[0].Result == nil || !strings.Contains(*listDir[0].Result, ".git/") {
		t.Fatalf("list_dir result %v", listDir[0].Result)
	}
	for _, ev := range toolEvents {
		if ev.Start == nil || ev.DurationMS == nil {
			t.Fatalf("tool event %s start/duration null, want recorded: %+v", ev.ID, ev)
		}
		if ev.Result == nil {
			t.Fatalf("tool event %s has no result", ev.ID)
		}
	}

	// Stable unique ids within the session.
	seen := map[string]bool{}
	for _, ev := range events {
		if ev.ID == "" {
			t.Fatal("event with empty id")
		}
		if seen[ev.ID] {
			t.Fatalf("duplicate event id %q", ev.ID)
		}
		seen[ev.ID] = true
	}
}

func w29Summaries(events []w29Event) []string {
	out := make([]string, 0, len(events))
	for _, ev := range events {
		out = append(out, ev.ID+":"+ev.Summary)
	}
	sort.Strings(out)
	return out
}
