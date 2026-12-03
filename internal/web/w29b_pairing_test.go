package web

// WEB-29b T2/T3: actions and stored tool results pair by tool_call_id, never by
// tool name or row order; an orphan tool message stays one TOOL event; and the
// tool-call-only model summary is the recorded call names, not invented text.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/store"
)

type w29bCall struct {
	ID   string
	Name string
	Args string
}

func w29bToolCallJSON(calls ...w29bCall) []byte {
	type function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}
	type call struct {
		ID       string   `json:"id"`
		Type     string   `json:"type"`
		Function function `json:"function"`
	}
	out := make([]call, 0, len(calls))
	for _, item := range calls {
		out = append(out, call{ID: item.ID, Type: "function", Function: function{Name: item.Name, Arguments: item.Args}})
	}
	raw, _ := json.Marshal(out)
	return raw
}

func TestW29BParallelToolResultsPairByCallID(t *testing.T) {
	// Two parallel read_file calls in one step, with the stored tool results in
	// reverse order and the action rows also in reverse execution order.
	msgs := []store.Message{
		{Seq: 1, Role: "user", Content: "read both"},
		{Seq: 2, Role: "assistant", ToolCalls: w29bToolCallJSON(
			w29bCall{ID: "call-a", Name: "read_file", Args: `{"path":"a"}`},
			w29bCall{ID: "call-b", Name: "read_file", Args: `{"path":"b"}`},
		)},
		{Seq: 5, Role: "tool", ToolCallID: "call-b", Content: "result-b"},
		{Seq: 6, Role: "tool", ToolCallID: "call-a", Content: "result-a"},
	}
	acts := []store.ActionRow{
		{Seq: 4, Tool: "read_file", Args: []byte(`{"path":"b"}`), Kind: "read", Output: "result-b", ToolCallID: "call-b"},
		{Seq: 3, Tool: "read_file", Args: []byte(`{"path":"a"}`), Kind: "read", Output: "result-a", ToolCallID: "call-a"},
	}
	events := buildTrajectory(msgs, acts, nil)
	var tools []trajectoryDetailEvent
	for _, ev := range events {
		if ev.Kind == "TOOL" {
			tools = append(tools, ev)
		}
	}
	if len(tools) != 2 {
		t.Fatalf("tool events %d, want 2 (one per call): %+v", len(tools), tools)
	}
	byCall := map[string]trajectoryDetailEvent{}
	for _, ev := range tools {
		if len(ev.ToolCalls) != 1 || ev.ToolCalls[0].ID == "" {
			t.Fatalf("tool event has no call id: %+v", ev)
		}
		if ev.Result == nil {
			t.Fatalf("tool event %s has no result", ev.ToolCalls[0].ID)
		}
		byCall[ev.ToolCalls[0].ID] = ev
	}
	if got := *byCall["call-a"].Result; got != "result-a" {
		t.Fatalf("call-a result %q, want result-a (paired by tool_call_id)", got)
	}
	if got := *byCall["call-b"].Result; got != "result-b" {
		t.Fatalf("call-b result %q, want result-b (paired by tool_call_id)", got)
	}
}

func TestW29BOrphanToolMessageStaysOneEvent(t *testing.T) {
	msgs := []store.Message{
		{Seq: 1, Role: "user", Content: "read"},
		{Seq: 2, Role: "assistant", ToolCalls: w29bToolCallJSON(w29bCall{ID: "call-orphan", Name: "read_file", Args: `{"path":"x"}`})},
		{Seq: 3, Role: "tool", ToolCallID: "call-orphan", Content: "orphan-output"},
	}
	events := buildTrajectory(msgs, nil, nil)
	var tools []trajectoryDetailEvent
	for _, ev := range events {
		if ev.Kind == "TOOL" {
			tools = append(tools, ev)
		}
	}
	if len(tools) != 1 {
		t.Fatalf("orphan tool events %d, want exactly 1: %+v", len(tools), tools)
	}
	if tools[0].Result == nil || *tools[0].Result != "orphan-output" {
		t.Fatalf("orphan result %v, want orphan-output", tools[0].Result)
	}
	if len(tools[0].ToolCalls) != 1 || tools[0].ToolCalls[0].ID != "call-orphan" {
		t.Fatalf("orphan call block %+v", tools[0].ToolCalls)
	}
	// A second stored copy of the same result must not duplicate the event.
	msgs = append(msgs, store.Message{Seq: 4, Role: "tool", ToolCallID: "call-orphan", Content: "orphan-output"})
	events = buildTrajectory(msgs, nil, nil)
	tools = tools[:0]
	for _, ev := range events {
		if ev.Kind == "TOOL" {
			tools = append(tools, ev)
		}
	}
	if len(tools) != 1 {
		t.Fatalf("duplicated orphan tool events %d, want 1", len(tools))
	}
}

func TestW29BModelSummaryIsTheRecordedCallNames(t *testing.T) {
	msgs := []store.Message{
		{Seq: 1, Role: "user", Content: "write"},
		{Seq: 2, Role: "assistant", ToolCalls: w29bToolCallJSON(
			w29bCall{ID: "c1", Name: "list_dir", Args: "{}"},
			w29bCall{ID: "c2", Name: "write_file", Args: "{}"},
		)},
	}
	events := buildTrajectory(msgs, nil, nil)
	var model *trajectoryDetailEvent
	for i := range events {
		if events[i].Kind == "ASSISTANT" {
			model = &events[i]
		}
	}
	if model == nil {
		t.Fatal("no assistant event")
	}
	// Derived from the recorded provider call blocks, in recorded order.
	want := "calls list_dir, write_file"
	if model.Summary != want {
		t.Fatalf("model summary %q, want the recorded call names %q", model.Summary, want)
	}
	// Every name in the summary is one of the recorded tool-call names.
	for _, name := range strings.Split(strings.TrimPrefix(model.Summary, "calls "), ", ") {
		found := false
		for _, block := range model.ToolCalls {
			if block.Name == name {
				found = true
			}
		}
		if !found {
			t.Fatalf("summary name %q is not a recorded call: %+v", name, model.ToolCalls)
		}
	}
}

func TestW29BLegacyActionWithoutCallIDMatchesExactArguments(t *testing.T) {
	// WEB-29 rows have no tool_call_id; the fallback may only use the exact
	// recorded arguments (not the tool name or order).
	msgs := []store.Message{
		{Seq: 1, Role: "user", Content: "read"},
		{Seq: 2, Role: "assistant", ToolCalls: w29bToolCallJSON(
			w29bCall{ID: "c1", Name: "read_file", Args: `{"path":"a"}`},
			w29bCall{ID: "c2", Name: "read_file", Args: `{"path":"b"}`},
		)},
	}
	acts := []store.ActionRow{
		{Seq: 3, Tool: "read_file", Args: []byte(`{"path": "b"}`), Kind: "read", Output: "B"},
		{Seq: 4, Tool: "read_file", Args: []byte(`{"path":"a"}`), Kind: "read", Output: "A"},
	}
	events := buildTrajectory(msgs, acts, nil)
	var tools []trajectoryDetailEvent
	for _, ev := range events {
		if ev.Kind == "TOOL" {
			tools = append(tools, ev)
		}
	}
	if len(tools) != 2 {
		t.Fatalf("tools %d, want 2", len(tools))
	}
	ids := map[string]string{}
	for _, ev := range tools {
		if len(ev.ToolCalls) == 1 {
			ids[ev.ToolCalls[0].ID] = *ev.Result
		}
	}
	if ids["c2"] != "B" || ids["c1"] != "A" {
		t.Fatalf("legacy argument pairing mapped %v, want c1=A c2=B", ids)
	}
}

var _ = context.Background
var _ = event.ToolCallBlock{}
