package web_test

// WEB-24 Track T: the deeper trajectory contract (F9). GET
// /api/sessions/{id}/trajectory must keep its historical shape and extend every
// event with turn/step/schema/result_preview/timing/tokens/reasoning/tool_calls;
// fields that were not recorded stay null (nothing is invented). The live SSE
// page stream gains the model_call kind, which the terminal and headless sinks
// ignore (the frozen suites are untouched). Both checks skip with a clear reason
// until Track D's data layer merges.

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// r24TrajectoryEvent is one decoded trajectory row, kept generic so the test
// can tell the historical fields from the F9 extension.
type r24TrajectoryEvent = map[string]any

// r24GetTrajectory reads one trajectory through the authenticated browser.
func r24GetTrajectory(t *testing.T, server *approvalServer, sessionID string) []r24TrajectoryEvent {
	t.Helper()
	resp, err := server.browser.Get(server.base + "/api/sessions/" + sessionID + "/trajectory")
	if err != nil {
		t.Fatalf("GET trajectory: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read trajectory: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET trajectory: status %d body %s", resp.StatusCode, raw)
	}
	var out struct {
		Events []r24TrajectoryEvent `json:"events"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode trajectory: %v (body %s)", err, raw)
	}
	return out.Events
}

// r24DriveBuildTurn runs one real build turn with a tool call and a finish and
// returns its session id.
func r24DriveBuildTurn(t *testing.T, server *approvalServer) string {
	t.Helper()
	turnID, sessionID := server.postTurnIDs("write a file", "")
	stream := server.openEvents()
	defer stream.close()
	plan, _ := nextQuestion(t, stream, "plan_approval")
	server.answerQuestion(turnID, plan.QuestionID, "approve_all")
	assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")
	return sessionID
}

// TestR24TrajectoryDetailSkip pins the extended trajectory fields once Track D
// merges. Legacy events keep their value fields; the extension may be null for
// fields that were not recorded but may never invent a tool name or timing.
func TestR24TrajectoryDetailSkip(t *testing.T) {
	server := startB7Web(t, buildDecision,
		approvalPlan("write a file", []string{"a.txt"}, nil),
		approvalToolCall("w1", "write_file", map[string]any{"path": "a.txt", "content": "hello\n"}),
		testsupport.FinishCall(),
	)
	sessionID := r24DriveBuildTurn(t, server)
	events := r24GetTrajectory(t, server, sessionID)
	if len(events) == 0 {
		t.Fatal("trajectory has no events after a build turn")
	}
	if _, extended := events[0]["turn"]; !extended {
		t.Skip("trajectory events do not carry the WEB-24 fields yet (Track D has not merged llm_calls)")
	}
	r24AssertExtendedTrajectory(t, events)

	// No invented data: a session with only messages (a plain answer turn) must
	// not report tool schemas or tool calls.
	plain := startB7Web(t, approvalAnswerDecision, testsupport.ContentMessage("just an answer"))
	plainTurnID, plainSession := plain.postTurnIDs("hello", "")
	stream := plain.openEvents()
	defer stream.close()
	assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")
	_ = plainTurnID
	for _, event := range r24GetTrajectory(t, plain, plainSession) {
		if kind, _ := event["kind"].(string); kind != "TOOL" {
			if call, ok := event["tool_calls"]; ok && call != nil {
				t.Fatalf("a non-tool event invents tool_calls: %v", event)
			}
			if schema, ok := event["schema"].(string); ok && schema != "" {
				t.Fatalf("a non-tool event reports schema %q: %v", schema, event)
			}
		}
	}
}

// TestR24PostgresTrajectoryDetailSkip is the Postgres variant of the extended
// trajectory check: the additive migration must fill the same fields.
func TestR24PostgresTrajectoryDetailSkip(t *testing.T) {
	server := startPostgresWeb(t, buildDecision,
		approvalPlan("write a file", []string{"a.txt"}, nil),
		approvalToolCall("w1", "write_file", map[string]any{"path": "a.txt", "content": "hello\n"}),
		testsupport.FinishCall(),
	)
	sessionID := r24DriveBuildTurn(t, server.approvalServer)
	events := r24GetTrajectory(t, server.approvalServer, sessionID)
	if len(events) == 0 {
		t.Fatal("trajectory has no events after a build turn")
	}
	if _, extended := events[0]["turn"]; !extended {
		t.Skip("trajectory events do not carry the WEB-24 fields yet (Track D has not merged llm_calls)")
	}
	r24AssertExtendedTrajectory(t, events)
}

// TestR24ModelCallFrameSkip pins the live model_call frame shape once Track D
// emits it: the page stream carries it, all keys are present and typed as the
// contract says, and no other frame kind is added to the historical set.
func TestR24ModelCallFrameSkip(t *testing.T) {
	server := startB7Web(t, approvalAnswerDecision, testsupport.ContentMessage("the answer"))
	_, _ = server.postTurnIDs("hello", "")
	stream := server.openEvents()
	defer stream.close()
	if _, ok := stream.next(); !ok {
		t.Fatal("stream ended before turn_started")
	}
	var modelCalls []map[string]any
	for {
		frame, ok := stream.next()
		if !ok {
			t.Fatalf("stream ended before stream_closed; model frames %v", frameTypes(nil))
		}
		if frame.Type == "model_call" {
			var envelope struct {
				Version int            `json:"version"`
				Type    string         `json:"type"`
				Data    map[string]any `json:"data"`
			}
			if err := json.Unmarshal(frame.Data, &envelope); err != nil {
				t.Fatalf("decode model_call frame: %v (data %s)", err, frame.Data)
			}
			if envelope.Version != 1 || envelope.Type != "model_call" || envelope.Data == nil {
				t.Fatalf("model_call frame envelope %+v, want version 1 and its data block", envelope)
			}
			modelCalls = append(modelCalls, envelope.Data)
		}
		if frame.Type == "stream_closed" {
			break
		}
	}
	if len(modelCalls) == 0 {
		t.Skip("no model_call frame yet (Track D's versioned event has not merged)")
	}
	for _, data := range modelCalls {
		r24AssertModelCall(t, data)
	}
	// The model_call payload carries no prompt or prompt text: only metadata.
	for _, data := range modelCalls {
		for _, key := range []string{"prompt", "messages", "text", "content"} {
			if _, ok := data[key]; ok {
				t.Fatalf("model_call leaks %q: %v", key, data)
			}
		}
	}
}

// r24AssertExtendedTrajectory checks the F9 extension over every event.
func r24AssertExtendedTrajectory(t *testing.T, events []r24TrajectoryEvent) {
	t.Helper()
	lastTurn := 0
	for _, event := range events {
		turn, ok := event["turn"].(float64)
		if !ok || turn < 1 || turn != float64(int(turn)) {
			t.Fatalf("event %v has no usable 1-based turn", event)
		}
		if int(turn) < lastTurn {
			t.Fatalf("turn numbers go backwards: %v", event)
		}
		lastTurn = int(turn)
		step, ok := event["step"].(float64)
		if !ok {
			t.Fatalf("event %v has no usable step", event)
		}
		lane, _ := event["lane"].(string)
		if lane == "input" {
			// Input rows start a turn, not a model/tool step; 0 is the contract.
			if step < 0 || step != float64(int(step)) {
				t.Fatalf("input event %v has an invalid step %v", event, step)
			}
		} else if step < 1 {
			t.Fatalf("model/tool event %v has no usable 1-based step", event)
		}
		schema, ok := event["schema"].(string)
		if !ok {
			t.Fatalf("event %v has no string schema", event)
		}
		if kind, _ := event["kind"].(string); kind == "TOOL" && schema == "" {
			t.Fatalf("tool event %v has an empty schema", event)
		} else if kind != "TOOL" && schema != "" {
			t.Fatalf("non-tool event %v reports schema %q", event, schema)
		}
		preview, ok := event["result_preview"].(string)
		if !ok || strings.ContainsAny(preview, "\r\n") {
			t.Fatalf("event %v result_preview %q is not one line", event, preview)
		}
		// timing: null or the documented object; never a partial object.
		if timing, present := event["timing"]; present && timing != nil {
			object, ok := timing.(map[string]any)
			if !ok {
				t.Fatalf("event %v timing %v is not an object or null", event, timing)
			}
			for _, key := range []string{"started_at", "duration_ms", "first_token_ms", "generation_ms", "throughput_tps"} {
				if _, ok := object[key]; !ok {
					t.Fatalf("timing %v lacks %q", object, key)
				}
			}
			if started, _ := object["started_at"].(string); started != "" {
				if _, err := time.Parse(time.RFC3339, started); err != nil {
					t.Fatalf("timing started_at %q is not RFC3339", started)
				}
			}
		}
		// tokens: null or prompt/completion/reasoning numbers-or-null.
		if tokens, present := event["tokens"]; present && tokens != nil {
			object, ok := tokens.(map[string]any)
			if !ok {
				t.Fatalf("event %v tokens %v is not an object or null", event, tokens)
			}
			for _, key := range []string{"prompt", "completion", "reasoning"} {
				value, present := object[key]
				if !present {
					t.Fatalf("tokens %v lacks %q", object, key)
				}
				if value != nil {
					if number, ok := value.(float64); !ok || number < 0 {
						t.Fatalf("tokens %v key %q is %v, want a count or null", object, key, value)
					}
				}
			}
		}
		if reasoning, present := event["reasoning"]; present && reasoning != nil {
			if _, ok := reasoning.(string); !ok {
				t.Fatalf("event %v reasoning is %T, want a string or null", event, reasoning)
			}
		}
		if calls, present := event["tool_calls"]; present && calls != nil {
			rows, ok := calls.([]any)
			if !ok {
				t.Fatalf("event %v tool_calls is %T, want an array or null", event, calls)
			}
			for _, row := range rows {
				object, ok := row.(map[string]any)
				if !ok {
					t.Fatalf("tool_calls row %v is not an object", row)
				}
				for _, key := range []string{"id", "name", "arguments"} {
					if _, ok := object[key].(string); !ok {
						t.Fatalf("tool_calls row %v lacks string %q", object, key)
					}
				}
			}
		}
	}
}

// r24AssertModelCall checks one model_call payload against the contract.
func r24AssertModelCall(t *testing.T, data map[string]any) {
	t.Helper()
	model, ok := data["model"].(string)
	if !ok || strings.TrimSpace(model) == "" {
		t.Fatalf("model_call model %v is empty", data["model"])
	}
	started, ok := data["started_at"].(string)
	if !ok {
		t.Fatalf("model_call started_at %v is not a string", data["started_at"])
	}
	if _, err := time.Parse(time.RFC3339, started); err != nil {
		t.Fatalf("model_call started_at %q is not RFC3339", started)
	}
	if duration, ok := data["duration_ms"].(float64); !ok || duration < 0 {
		t.Fatalf("model_call duration_ms %v is not a non-negative number", data["duration_ms"])
	}
	for _, key := range []string{"first_token_ms", "generation_ms", "prompt_tokens", "completion_tokens", "reasoning_tokens"} {
		if value, present := data[key]; present && value != nil {
			if number, ok := value.(float64); !ok || number < 0 {
				t.Fatalf("model_call %s is %v, want a count or null", key, value)
			}
		}
	}
	if reasoning, present := data["reasoning"]; present && reasoning != nil {
		if _, ok := reasoning.(string); !ok {
			t.Fatalf("model_call reasoning is %T, want a string or null", reasoning)
		}
	}
	if calls, present := data["tool_calls"]; present && calls != nil {
		rows, ok := calls.([]any)
		if !ok {
			t.Fatalf("model_call tool_calls is %T, want an array or null", calls)
		}
		for _, row := range rows {
			object, ok := row.(map[string]any)
			if !ok {
				t.Fatalf("model_call tool_calls row %v is not an object", row)
			}
			for _, key := range []string{"id", "name", "arguments"} {
				if _, ok := object[key].(string); !ok {
					t.Fatalf("model_call tool_calls row %v lacks string %q", object, key)
				}
			}
		}
	}
}
