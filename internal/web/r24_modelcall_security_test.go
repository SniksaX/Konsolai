package web_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// r24ModelCallKeys is the documented wire shape of one model_call frame.
var r24ModelCallKeys = []string{
	"model", "started_at", "duration_ms", "first_token_ms", "generation_ms",
	"prompt_tokens", "completion_tokens", "reasoning_tokens", "reasoning", "tool_calls",
}

// r24OptionalModelCallKeys may appear on top of the required keys: numbers
// only, sent when known (v0.8.3 cached tokens and the context window).
var r24OptionalModelCallKeys = map[string]bool{"cached_tokens": true, "context_window": true}

// r24TrajectoryKeys is the documented F9 extended trajectory event shape.
var r24TrajectoryKeys = []string{
	"id", "kind", "lane", "summary", "detail", "start", "duration_ms", "tokens", "result",
	"turn", "step", "schema", "result_preview", "timing", "reasoning", "tool_calls",
}

// r24LeakPatterns are the things an SSE frame or an API body must never carry:
// endpoint URLs, credentials, DSNs, headers, local machine paths, SQL.
var r24LeakPatterns = []string{
	"http://", "https://", "postgres://", "postgresql://", "Authorization",
	"Bearer ", "api_key", "DATABASE_URL", "secrets.yaml", "/ho" + "me/", "SELECT ",
}

// r24FindLeak scans one JSON body for the leak patterns and returns the first.
func r24FindLeak(body string) string {
	for _, pattern := range r24LeakPatterns {
		if strings.Contains(body, pattern) {
			return pattern
		}
	}
	return ""
}

// TestR24ModelCallFrameSecurity is the F9 live half: the real /events stream
// carries model_call frames as version-stamped envelopes with exactly the
// documented keys and no endpoint URL, key or local path, and it arrives before
// the terminal frames. Terminal/headless sinks ignore the kind (their frozen
// suites stay green unmodified); this test covers the page stream.
func TestR24ModelCallFrameSecurity(t *testing.T) {
	body, _ := json.Marshal(finishCallMessage("the answer"))
	server := startFinishStoringServer(t, approvalActDecision,
		testsupport.Assistant(testsupport.ToolCall("finish-1", "finish", string(body))))
	turnID, _ := server.postTurnIDs("do the thing", "act")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	frames := stream.collectUntilClosed()

	seen := 0
	seenIndex := -1
	endedIndex := -1
	for index, frame := range frames {
		switch frame.Type {
		case "model_call":
			seen++
			if seenIndex < 0 {
				seenIndex = index
			}
			var envelope struct {
				Version int             `json:"version"`
				Type    string          `json:"type"`
				Data    json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(frame.Data, &envelope); err != nil {
				t.Fatalf("model_call is not a JSON envelope: %v (%s)", err, frame.Data)
			}
			if envelope.Version != 1 || envelope.Type != "model_call" {
				t.Fatalf("model_call envelope version=%d type=%q", envelope.Version, envelope.Type)
			}
			var data map[string]json.RawMessage
			if err := json.Unmarshal(envelope.Data, &data); err != nil {
				t.Fatalf("model_call data: %v", err)
			}
			for _, key := range r24ModelCallKeys {
				if _, ok := data[key]; !ok {
					t.Fatalf("model_call data misses %q: %s", key, envelope.Data)
				}
			}
			optional := 0
			for key, raw := range data {
				if r24OptionalModelCallKeys[key] {
					var n int
					if err := json.Unmarshal(raw, &n); err != nil {
						t.Fatalf("model_call %s is not a number: %s", key, raw)
					}
					optional++
				}
			}
			if len(data)-optional != len(r24ModelCallKeys) {
				t.Fatalf("model_call data has %d keys, want %d: %s", len(data), len(r24ModelCallKeys), envelope.Data)
			}
			var model string
			_ = json.Unmarshal(data["model"], &model)
			if model != "test" {
				t.Fatalf("model_call model %q, want the configured name", model)
			}
			var started string
			_ = json.Unmarshal(data["started_at"], &started)
			if _, err := time.Parse(time.RFC3339, started); err != nil {
				t.Fatalf("model_call started_at %q: %v", started, err)
			}
			var duration int64
			_ = json.Unmarshal(data["duration_ms"], &duration)
			if duration < 0 {
				t.Fatalf("model_call duration_ms %d", duration)
			}
			if leak := r24FindLeak(string(frame.Data)); leak != "" {
				t.Fatalf("model_call frame leaks %q: %s", leak, frame.Data)
			}
		case "turn_ended":
			endedIndex = index
		}
	}
	if seen == 0 {
		t.Fatalf("no model_call frame in %v", frameTypes(frames))
	}
	if seenIndex < 0 || endedIndex < 0 || seenIndex > endedIndex {
		t.Fatalf("model_call order: frame %d, turn_ended %d in %v", seenIndex, endedIndex, frameTypes(frames))
	}
}

// TestR24TrajectorySecurity is the F9 stored half: GET
// /api/sessions/{id}/trajectory is a cookie route, keeps the documented extended
// event keys (null only when nothing was recorded), carries no endpoint URL,
// key, DSN or local path, and answers the plain 404 for unknown ids.
func TestR24TrajectorySecurity(t *testing.T) {
	body, _ := json.Marshal(finishCallMessage("the answer"))
	server := startFinishStoringServer(t, approvalActDecision,
		testsupport.Assistant(testsupport.ToolCall("finish-1", "finish", string(body))))
	_, sessionID := server.postTurnIDs("do the thing", "act")
	stream := server.openEvents()
	defer stream.close()
	stream.collectUntilClosed()

	status, raw := server.getRaw("/api/sessions/" + sessionID + "/trajectory")
	if status != http.StatusOK {
		t.Fatalf("trajectory status %d: %s", status, raw)
	}
	var bodyJSON struct {
		Events []map[string]json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(raw, &bodyJSON); err != nil {
		t.Fatalf("trajectory body: %v (%s)", err, raw)
	}
	if len(bodyJSON.Events) == 0 {
		t.Fatal("trajectory has no events")
	}
	timingSeen := false
	for _, event := range bodyJSON.Events {
		for _, key := range r24TrajectoryKeys {
			if _, ok := event[key]; !ok {
				t.Fatalf("trajectory event misses %q: %v", key, event)
			}
		}
		if len(event) != len(r24TrajectoryKeys) {
			t.Fatalf("trajectory event has %d keys, want %d: %v", len(event), len(r24TrajectoryKeys), event)
		}
		if rawTiming, ok := event["timing"]; ok && string(rawTiming) != "null" {
			timingSeen = true
			var timing map[string]json.RawMessage
			if err := json.Unmarshal(rawTiming, &timing); err != nil {
				t.Fatalf("timing block: %v", err)
			}
			for _, key := range []string{"started_at", "duration_ms", "first_token_ms", "generation_ms", "throughput_tps"} {
				if _, ok := timing[key]; !ok {
					t.Fatalf("timing misses %q: %s", key, rawTiming)
				}
			}
		}
	}
	if !timingSeen {
		t.Fatal("no trajectory event carries the recorded model-call timing")
	}
	if leak := r24FindLeak(string(raw)); leak != "" {
		t.Fatalf("trajectory body leaks %q: %s", leak, raw)
	}

	// Unknown and malformed ids stay the plain JSON 404 (no path, no SQL).
	for _, target := range []string{"/api/sessions/does-not-exist/trajectory", "/api/sessions/%2Fetc%2Ftrajectory/trajectory"} {
		status, raw := server.getRaw(target)
		if status != http.StatusNotFound {
			t.Fatalf("%s: status %d body %s, want 404", target, status, raw)
		}
		if leak := r24FindLeak(string(raw)); leak != "" {
			t.Fatalf("%s leaks %q: %s", target, leak, raw)
		}
	}
}
