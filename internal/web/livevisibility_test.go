package web_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// liveVisibilityStart is a controlled core stream: it publishes one of each
// live-visibility event between historical frames and returns, so the turn ends
// normally. It proves the page's SSE stream forwards the new kinds with the
// documented wire shapes, in order.
func liveVisibilityStart() web.StartTurn {
	return func(_ context.Context, _ web.TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
		sink.Emit(event.TurnStarted{})
		sink.Emit(event.ModelStatus{Phase: event.ModelWaitingFirstToken, Tokens: 0, ElapsedMS: 0})
		sink.Emit(event.ToolStarted{ID: "call-1", Tool: "run_shell", Summary: "run: echo live"})
		sink.Emit(event.ToolOutput{ID: "call-1", Delta: "live\n"})
		sink.Emit(event.ToolOutput{ID: "call-1", Delta: "", Truncated: true})
		sink.Emit(event.ToolFinished{ID: "call-1", OK: true, Meta: "exit 0"})
		sink.Emit(event.FileChanged{Path: "a.txt", IsNew: true, LinesAdded: 1, Diff: "--- /dev/null\n+++ b/a.txt\n+live\n"})
		sink.Emit(event.ModelStatus{Phase: event.ModelStreaming, Tokens: 4, ElapsedMS: 250})
		sink.Emit(event.TextDelta{Text: "done\n"})
		sink.Emit(event.AnswerEnded{Text: "done\n", Kind: event.AnswerFinal})
		return turn.Result{}
	}
}

// TestLiveVisibilityFramesReachThePageStream pins R6/R13's server half: the
// page's GET /events stream forwards model_status, tool_output and file_changed
// as version-stamped frames with the contract payloads, in emission order.
func TestLiveVisibilityFramesReachThePageStream(t *testing.T) {
	server := startApprovalSiteTuned(t, "ask", approvalActDecision, nil, nil,
		func(_ config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, _ string) web.StartTurn {
			return liveVisibilityStart()
		})
	server.postTurn("show the live stream", "")
	stream := server.openEvents()
	defer stream.close()
	frames := stream.collectUntilClosed()

	type wireFrame struct {
		Version int             `json:"version"`
		Type    string          `json:"type"`
		Data    json.RawMessage `json:"data"`
	}
	byType := map[string][]map[string]any{}
	order := make([]string, 0, len(frames))
	for _, frame := range frames {
		if frame.Type == "stream_closed" {
			// The terminal stream_closed payload is unversioned by contract; it is
			// covered by the turn tests, not by the live-visibility shapes.
			order = append(order, frame.Type)
			continue
		}
		var envelope wireFrame
		if err := json.Unmarshal(frame.Data, &envelope); err != nil {
			t.Fatalf("%s frame is not a versioned envelope: %v (%s)", frame.Type, err, frame.Data)
		}
		if envelope.Version != event.Version || envelope.Type != frame.Type {
			t.Fatalf("%s frame envelope %d/%q", frame.Type, envelope.Version, envelope.Type)
		}
		order = append(order, frame.Type)
		if !web.IsLiveVisibilityEventType(frame.Type) {
			continue
		}
		var payload map[string]any
		if err := json.Unmarshal(envelope.Data, &payload); err != nil {
			t.Fatalf("%s payload: %v (%s)", frame.Type, err, envelope.Data)
		}
		byType[frame.Type] = append(byType[frame.Type], payload)
	}

	// model_status: both phases with the documented keys.
	statuses := byType["model_status"]
	if len(statuses) != 2 {
		t.Fatalf("%d model_status frames, want 2: %v", len(statuses), order)
	}
	if statuses[0]["phase"] != event.ModelWaitingFirstToken || statuses[0]["tokens"] != float64(0) {
		t.Fatalf("first model_status %v", statuses[0])
	}
	if statuses[1]["phase"] != event.ModelStreaming || statuses[1]["tokens"] != float64(4) || statuses[1]["elapsed_ms"] != float64(250) {
		t.Fatalf("second model_status %v", statuses[1])
	}

	// tool_output: the live delta and the single truncated closing frame.
	outputs := byType["tool_output"]
	if len(outputs) != 2 {
		t.Fatalf("%d tool_output frames, want 2: %v", len(outputs), order)
	}
	if outputs[0]["id"] != "call-1" || outputs[0]["delta"] != "live\n" || outputs[0]["truncated"] != false {
		t.Fatalf("live tool_output %v", outputs[0])
	}
	if outputs[1]["truncated"] != true {
		t.Fatalf("truncated tool_output %v", outputs[1])
	}

	// file_changed: the relative path, the new-file marker and the diff.
	changes := byType["file_changed"]
	if len(changes) != 1 {
		t.Fatalf("%d file_changed frames, want 1: %v", len(changes), order)
	}
	change := changes[0]
	if change["path"] != "a.txt" || change["is_new"] != true || change["is_deleted"] != false {
		t.Fatalf("file_changed frame %v", change)
	}
	if change["lines_added"] != float64(1) || change["diff"] == "" {
		t.Fatalf("file_changed diff/flags %v", change)
	}
	for _, legacy := range []string{"kind", "additions", "deletions"} {
		if _, ok := change[legacy]; ok {
			t.Fatalf("file_changed frame still carries the historical %q", legacy)
		}
	}

	// Order: model status first, tool frames next, file_changed after the tool
	// finished, final status after the change, all before the terminal pair.
	index := func(typ string, occurrence int) int {
		seen := 0
		for i, got := range order {
			if got != typ {
				continue
			}
			if seen == occurrence {
				return i
			}
			seen++
		}
		return -1
	}
	firstStatus := index("model_status", 0)
	toolStarted := index("tool_started", 0)
	liveOutput := index("tool_output", 0)
	toolFinished := index("tool_finished", 0)
	fileChanged := index("file_changed", 0)
	lastStatus := index("model_status", 1)
	if !(firstStatus < toolStarted && toolStarted < liveOutput && liveOutput < toolFinished &&
		toolFinished < fileChanged && fileChanged < lastStatus) {
		t.Fatalf("live frame order %v", order)
	}
	if tail := order[len(order)-2:]; tail[0] != "turn_ended" || tail[1] != "stream_closed" {
		t.Fatalf("stream tail %v", tail)
	}

	// The predicate a filtered refactor must consult accepts every emitted kind.
	for _, typ := range []string{"file_changed", "model_status", "tool_output"} {
		if !web.IsLiveVisibilityEventType(typ) {
			t.Fatalf("%s is not a live visibility type", typ)
		}
	}
	if web.IsLiveVisibilityEventType("text_delta") {
		t.Fatal("text_delta is reported as a live visibility type")
	}
}
