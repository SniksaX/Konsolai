package web_test

// This file records the live SSE contract of the shipped web UI as small,
// deterministic golden fixtures under web/tests/fixtures/live. Each scenario
// drives the real production chain rebuilt here: web.New over the embedded
// dist (Options.Dist nil), the shared core runner from app.WebStarter and the
// scripted provider from internal/testsupport. The recorded frames are the exact
// order, event type and JSON payload the page consumes, with volatile fields
// normalised (session/question ids, durations, the random port of a remote
// model, streamed token counts) so a run on another machine or in CI produces
// the same bytes.
//
// KONSOLAI_UPDATE_LIVE_FIXTURES=1 go test ./internal/web -run TestLiveFixtures
// rewrites the fixture files; without it TestLiveFixtures fails when a fresh
// run drifts from the recorded files. The node replay tests (web/tests/live)
// consume the same files, so the client reducer is checked against the same
// sequences the server really sends.
//
// Fixture shape (one file per scenario, JSON, 2-space indent):
//
//	{
//	  "version": 1,
//	  "scenario": "answer",
//	  "description": "one plain answer turn…",
//	  "segments": 1,          // number of SSE connections recorded (2 = reattach)
//	  "keepalives": 0,        // ': keepalive' comments observed, not frames
//	  "reconnect_after_id": "7", // only on the reattach fixture
//	  "frames": [{"id": "1", "event": "turn_started", "data": {…}}, …],
//	  "expect": {
//	    "final": {"status": "finished", "exit_code": 0},
//	    "cards": ["answer:stream"]  // semantic cards the page must render
//	  }
//	}
//
// Cards are derived from the frames: "plan" for plan_shown, "question:<kind>"
// for every question, "tool:<name>" for every tool call and "answer:<kind>" for
// the answer block. The final block is copied from turn_ended; a sanitized
// "reason" appears there once the server adds one for failed/aborted turns.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

const (
	// liveFixtureVersion is the fixture JSON format version this test writes and
	// reads; bump it when the shape changes (the node replay tests read it too).
	liveFixtureVersion = 1
	// liveUpdateEnv, set to "1", rewrites every fixture from the current server.
	liveUpdateEnv = "KONSOLAI_UPDATE_LIVE_FIXTURES"
)

// liveDeadline bounds one ordinary scenario. Every stream read inside it has the
// same deadline, so a hung turn fails the test instead of the package.
var liveDeadline = scaledTestTimeout(30 * time.Second)

// liveFixturesDir is web/tests/fixtures/live from the internal/web package dir.
var liveFixturesDir = filepath.Join("..", "..", "web", "tests", "fixtures", "live")

// capturedFrame is one raw SSE frame while a scenario runs. data is the frame
// payload as the server sent it; liveNormalize rewrites the volatile fields.
type capturedFrame struct {
	id    string
	event string
	data  json.RawMessage
}

// liveFrame is one recorded frame in the fixture JSON.
type liveFrame struct {
	ID    string `json:"id"`
	Event string `json:"event"`
	Data  any    `json:"data"`
}

// liveFinal is the expected outcome of one scenario, copied from turn_ended.
type liveFinal struct {
	Status   string `json:"status"`
	ExitCode int    `json:"exit_code"`
	// Reason is the sanitized failure reason, absent while the server has none.
	Reason string `json:"reason,omitempty"`
}

// liveExpect is the semantic outcome node replay tests assert on.
type liveExpect struct {
	Final liveFinal `json:"final"`
	Cards []string  `json:"cards"`
}

// liveFixture is one recorded scenario file.
type liveFixture struct {
	Version     int    `json:"version"`
	Scenario    string `json:"scenario"`
	Description string `json:"description"`
	Segments    int    `json:"segments"`
	Keepalives  int    `json:"keepalives,omitempty"`
	// ReconnectAfterID is the Last-Event-ID the reattach scenario resumed from.
	ReconnectAfterID string      `json:"reconnect_after_id,omitempty"`
	Frames           []liveFrame `json:"frames"`
	Expect           liveExpect  `json:"expect"`
}

// liveScenario is one recorded scenario: a name, a description of the page flow
// and the function that drives the real server.
type liveScenario struct {
	name        string
	description string
	run         func(t *testing.T) liveCapture
}

// liveCapture is what one scenario run supplies before normalisation.
type liveCapture struct {
	frames           []capturedFrame
	segments         int
	keepalives       int
	reconnectAfterID string
}

// liveScenarios is the contract matrix: every frame sequence the page must
// survive, in the order the node replay tests read them.
func liveScenarios() []liveScenario {
	return []liveScenario{
		{
			name:        "answer",
			description: "one plain answer turn: streamed text, the final answer block and the end frames",
			run:         liveScenarioAnswer,
		},
		{
			name:        "lookup-tool-lines",
			description: "a lookup turn that runs one read-only tool: the tool lines land between the answer blocks",
			run:         liveScenarioLookup,
		},
		{
			name:        "build-plan-approved",
			description: "a build turn whose plan is approved from the page, then a scripted finish",
			run:         liveScenarioBuildApproved,
		},
		{
			name:        "build-plan-rejected",
			description: "a build turn whose plan the page rejects before the scripted finish",
			run:         liveScenarioBuildRejected,
		},
		{
			name:        "sensitive-write",
			description: "a code-running write after plan approve-all: the sensitive_write card is asked and approved",
			run:         liveScenarioSensitiveWrite,
		},
		{
			name:        "run-written-file",
			description: "a run_shell of a file written earlier in the turn: the run_written_file card is asked and approved",
			run:         liveScenarioRunWrittenFile,
		},
		{
			name:        "tool-output",
			description: "a run_shell printing command: the live stdout tool_output deltas reach the page while the tool runs",
			run:         liveScenarioToolOutput,
		},
		{
			name:        "remote-confirm-yes",
			description: "a remote-model turn: the remote_confirm card is answered yes and the model call proceeds",
			run:         liveScenarioRemoteYes,
		},
		{
			name:        "remote-confirm-no",
			description: "a remote-model turn: the remote_confirm card is answered no and the turn fails without a model call",
			run:         liveScenarioRemoteNo,
		},
		{
			name:        "cancel-silent-model-call",
			description: "a turn cancelled from the page while the answer model call is silent: no text, a closed aborted turn",
			run:         liveScenarioCancelSilent,
		},
		{
			name:        "cancel-pending-question",
			description: "a turn cancelled from the page while a plan question is pending: the question is released and the turn aborts",
			run:         liveScenarioCancelPending,
		},
		{
			name:        "failed-provider",
			description: "a turn whose model endpoint fails: the turn ends failed instead of looking finished",
			run:         liveScenarioFailedProvider,
		},
		{
			name:        "long-silence",
			description: "a model call silent past the keepalive interval: the stream stays open, keepalives, then the frames",
			run:         liveScenarioLongSilence,
		},
		{
			name:        "reattach-after-drop",
			description: "the stream drops before the plan question and reconnects with Last-Event-ID: the question is replayed once",
			run:         liveScenarioReattach,
		},
	}
}

// TestLiveFixtures records or checks the live SSE contract fixtures. With
// KONSOLAI_UPDATE_LIVE_FIXTURES=1 it rewrites web/tests/fixtures/live; without
// it a fresh run must match the stored files byte for byte. The node replay
// tests under web/tests/live consume the same files.
func TestLiveFixtures(t *testing.T) {
	update := os.Getenv(liveUpdateEnv) == "1"
	// The scenarios chdir into their throwaway project dirs, so resolve the
	// fixture dir against the package dir once, before any subtest runs.
	fixturesDir, err := filepath.Abs(liveFixturesDir)
	if err != nil {
		t.Fatalf("resolve fixture dir: %v", err)
	}
	if update {
		if err := os.MkdirAll(fixturesDir, 0o755); err != nil {
			t.Fatalf("create fixture dir %s: %v", fixturesDir, err)
		}
	}
	if !update {
		t.Cleanup(func() { liveCheckFixtureTree(t, fixturesDir) })
	}
	for _, scenario := range liveScenarios() {
		scenario := scenario
		t.Run(scenario.name, func(t *testing.T) {
			capture := scenario.run(t)
			fixture := liveRecord(t, scenario, capture)
			raw, err := json.MarshalIndent(fixture, "", "  ")
			if err != nil {
				t.Fatalf("encode fixture: %v", err)
			}
			raw = append(raw, '\n')
			path := filepath.Join(fixturesDir, scenario.name+".json")
			if update {
				if err := os.WriteFile(path, raw, 0o644); err != nil {
					t.Fatalf("write %s: %v", path, err)
				}
				return
			}
			stored, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%s is missing or unreadable (%v); record the fixtures with %s=1 go test ./internal/web -run TestLiveFixtures", path, err, liveUpdateEnv)
			}
			if reason := liveFixtureDiff(stored, fixture); reason != "" {
				t.Fatalf("%s drifted from the live server: %s\nrecord the new contract with %s=1 go test ./internal/web -run TestLiveFixtures", path, reason, liveUpdateEnv)
			}
		})
	}
}

// liveRecord turns one raw capture into a fixture: it asserts the stream shape
// every scenario must have, normalises volatile values and derives the semantic
// expectation from the frames.
func liveRecord(t *testing.T, scenario liveScenario, capture liveCapture) liveFixture {
	t.Helper()
	frames, err := liveNormalize(capture.frames)
	if err != nil {
		t.Fatalf("%s: normalise frames: %v", scenario.name, err)
	}
	if len(frames) < 2 {
		t.Fatalf("%s: recorded %d frames, want at least turn_started and stream_closed", scenario.name, len(frames))
	}
	if frames[0].Event != "turn_started" {
		t.Fatalf("%s: first frame %q, want turn_started", scenario.name, frames[0].Event)
	}
	last := len(frames) - 1
	if frames[last].Event != "stream_closed" {
		t.Fatalf("%s: last frame %q, want stream_closed", scenario.name, frames[last].Event)
	}
	if frames[last-1].Event != "turn_ended" {
		t.Fatalf("%s: frame %d is %q, want turn_ended before stream_closed", scenario.name, last-1, frames[last-1].Event)
	}
	ended := liveTurnEnded(t, frames[last-1])
	closed := liveStreamClosed(t, frames[last])
	if ended.Status != closed.Status || ended.ExitCode != closed.ExitCode {
		t.Fatalf("%s: turn_ended %+v and stream_closed %+v disagree", scenario.name, ended, closed)
	}
	lastID := 0
	for i, frame := range frames {
		id, err := strconv.Atoi(frame.ID)
		if err != nil {
			t.Fatalf("%s: frame %d has non-numeric id %q", scenario.name, i, frame.ID)
		}
		if id <= lastID {
			t.Fatalf("%s: frame %d id %d does not increase from %d", scenario.name, i, id, lastID)
		}
		lastID = id
	}
	segments := capture.segments
	if segments == 0 {
		segments = 1
	}
	keepalives := 0
	if capture.keepalives > 0 {
		keepalives = 1
	}
	return liveFixture{
		Version:          liveFixtureVersion,
		Scenario:         scenario.name,
		Description:      scenario.description,
		Segments:         segments,
		Keepalives:       keepalives,
		ReconnectAfterID: capture.reconnectAfterID,
		Frames:           frames,
		Expect: liveExpect{
			Final: liveFinal{Status: ended.Status, ExitCode: ended.ExitCode, Reason: ended.Reason},
			Cards: liveCards(t, frames),
		},
	}
}

// liveTurnEnded decodes the turn_ended payload. The reason is optional: the
// fixture records whatever the server sends, so a server without failure
// reasons still records and the drift test compares like for like.
func liveTurnEnded(t *testing.T, frame liveFrame) liveFinal {
	t.Helper()
	data, ok := frame.Data.(map[string]any)
	if !ok {
		t.Fatalf("turn_ended frame payload %v is not an object", frame.Data)
	}
	payload, _ := data["data"].(map[string]any)
	out := liveFinal{}
	out.Status, _ = payload["status"].(string)
	if code, ok := payload["exit_code"].(float64); ok {
		out.ExitCode = int(code)
	}
	if reason, ok := payload["reason"].(string); ok {
		out.Reason = reason
	}
	return out
}

// liveStreamClosed decodes the final stream_closed payload.
func liveStreamClosed(t *testing.T, frame liveFrame) liveFinal {
	t.Helper()
	data, ok := frame.Data.(map[string]any)
	if !ok {
		t.Fatalf("stream_closed frame payload %v is not an object", frame.Data)
	}
	out := liveFinal{}
	out.Status, _ = data["status"].(string)
	if code, ok := data["exit_code"].(float64); ok {
		out.ExitCode = int(code)
	}
	return out
}

// liveCards derives the rendered cards the frame sequence must produce. The
// node replay tests map these markers onto the client tree.
func liveCards(t *testing.T, frames []liveFrame) []string {
	t.Helper()
	cards := make([]string, 0, len(frames))
	for _, frame := range frames {
		switch frame.Event {
		case "plan_shown":
			cards = append(cards, "plan")
		case "question":
			cards = append(cards, "question:"+liveQuestionKind(t, frame))
		case "tool_started":
			name := liveNestedString(t, frame, "tool")
			cards = append(cards, "tool:"+name)
		case "answer_ended":
			kind := liveNestedString(t, frame, "kind")
			cards = append(cards, "answer:"+kind)
		}
	}
	return cards
}

// liveQuestionKind reads the question kind from one question frame.
func liveQuestionKind(t *testing.T, frame liveFrame) string {
	t.Helper()
	data, ok := frame.Data.(map[string]any)
	if !ok {
		t.Fatalf("question frame payload %v is not an object", frame.Data)
	}
	if inner, ok := data["data"].(map[string]any); ok {
		data = inner
	}
	kind, _ := data["kind"].(string)
	if kind == "" {
		t.Fatalf("question frame has no kind: %v", frame.Data)
	}
	return kind
}

// liveNestedString reads one string field of the event's data object.
func liveNestedString(t *testing.T, frame liveFrame, key string) string {
	t.Helper()
	data, ok := frame.Data.(map[string]any)
	if !ok {
		t.Fatalf("%s frame payload %v is not an object", frame.Event, frame.Data)
	}
	payload, _ := data["data"].(map[string]any)
	value, _ := payload[key].(string)
	return value
}

// liveNormalize rewrites the volatile parts of the recorded frames so the
// fixture bytes are stable across runs: session ids, question ids, durations,
// the random test port in a remote host name and streamed token counts.
func liveNormalize(raw []capturedFrame) ([]liveFrame, error) {
	frames := make([]liveFrame, 0, len(raw))
	question := 0
	for _, frame := range raw {
		var data any
		if err := json.Unmarshal(frame.data, &data); err != nil {
			return nil, fmt.Errorf("decode %q frame: %w", frame.event, err)
		}
		data = liveNormalizeValue(data, &question)
		if frame.event == "model_status" {
			// The live model status carries an elapsed time and the streamed
			// token count; both depend on scheduling, so they are pinned to zero
			// like the other durations and token counters. The phases and keys
			// stay exactly as recorded.
			data = liveZeroModelStatus(data)
		}
		if frame.event == "turn_ended" {
			// WEB-33: the turn_ended footer carries the turn's WALL duration,
			// which depends on scheduling. Freeze it to zero so the recorded
			// contract (fields, status, tokens, fallback) stays byte-stable; the
			// live test TestFooterStatsAreWallTimeAndSummedTokens pins the real
			// non-zero value.
			data = livePinTurnEnded(data)
		}
		if frame.event == "model_call" {
			// The model_call frame carries call timings; only the start instant
			// and the durations depend on scheduling, so they are pinned. The
			// model, token counts, reasoning and tool calls stay as recorded.
			data = livePinModelCall(data)
		}
		frames = append(frames, liveFrame{ID: frame.id, Event: frame.event, Data: data})
	}
	return frames, nil
}

var (
	// liveRemoteHost matches the random-port endpoint a remote model confirmation
	// names; the port changes every run because the test listener is ephemeral.
	liveRemoteHost = regexp.MustCompile(`0\.0\.0\.0:\d+`)
	// liveTokenCount matches the streamed token counter of a busy label.
	liveTokenCount = regexp.MustCompile(`(· )\d+( tok)`)
)

// liveNormalizeText rewrites the volatile substrings of one recorded string.
func liveNormalizeText(text string) string {
	text = liveRemoteHost.ReplaceAllString(text, "0.0.0.0:port")
	text = liveTokenCount.ReplaceAllString(text, "${1}0${2}")
	return text
}

// livePinTurnEnded pins the scheduling-dependent wall duration of a finished
// turn to zero; every other field keeps its recorded value.
func livePinTurnEnded(value any) any {
	envelope, ok := value.(map[string]any)
	if !ok {
		return value
	}
	payload, ok := envelope["data"].(map[string]any)
	if !ok {
		return value
	}
	if _, ok := payload["duration_ms"]; ok {
		payload["duration_ms"] = float64(0)
	}
	return envelope
}

// liveZeroModelStatus pins the live model status counters that depend on
// scheduling (elapsed_ms and the streamed token count) so the recorded bytes
// are stable across runs; the phase and every other field stay as recorded.
func liveZeroModelStatus(value any) any {
	envelope, ok := value.(map[string]any)
	if !ok {
		return value
	}
	payload, ok := envelope["data"].(map[string]any)
	if !ok {
		return value
	}
	payload["elapsed_ms"] = float64(0)
	payload["tokens"] = float64(0)
	return envelope
}

// livePinModelCall pins the scheduling-dependent timing of one recorded model
// call: duration_ms, first_token_ms and generation_ms become zero and
// started_at becomes a fixed marker. A missing first-token or generation value
// is pinned to zero too, exactly like the live model-status counters; the
// model, token counts, reasoning and tool calls stay as recorded.
func livePinModelCall(value any) any {
	envelope, ok := value.(map[string]any)
	if !ok {
		return value
	}
	payload, ok := envelope["data"].(map[string]any)
	if !ok {
		return value
	}
	payload["duration_ms"] = float64(0)
	payload["first_token_ms"] = float64(0)
	payload["generation_ms"] = float64(0)
	payload["started_at"] = "started-at"
	return envelope
}

// liveNormalizeValue walks one decoded JSON value and normalises the volatile
// keys: session ids, question ids, *_ns durations and the text above.
func liveNormalizeValue(value any, question *int) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, item := range typed {
			switch key {
			case "session":
				if text, ok := item.(string); ok && text != "" {
					typed[key] = "session-1"
					continue
				}
			case "question_id":
				if text, ok := item.(string); ok && text != "" {
					*question++
					typed[key] = fmt.Sprintf("q%d", *question)
					continue
				}
			case "duration_ns", "max_step_ns", "model_time_ns", "tool_time_ns":
				typed[key] = float64(0)
				continue
			case "started_at":
				// 0.7.1: turn_started and tool_started carry the server clock.
				if text, ok := item.(string); ok && text != "" {
					typed[key] = "started-at"
					continue
				}
			}
			typed[key] = liveNormalizeValue(item, question)
		}
		return typed
	case []any:
		for i, item := range typed {
			typed[i] = liveNormalizeValue(item, question)
		}
		return typed
	case string:
		return liveNormalizeText(typed)
	default:
		return value
	}
}

// liveFixtureDiff explains why a fresh fixture differs from the stored bytes,
// or returns "" when they match. It compares the recorded structure rather than
// the raw bytes so the report points at the first drifted frame.
func liveFixtureDiff(stored []byte, fresh liveFixture) string {
	var want liveFixture
	if err := json.Unmarshal(stored, &want); err != nil {
		return fmt.Sprintf("stored fixture is not valid JSON: %v", err)
	}
	if want.Version != fresh.Version || want.Scenario != fresh.Scenario {
		return fmt.Sprintf("stored header %+v, fresh %+v", want.Scenario, fresh.Scenario)
	}
	if want.Segments != fresh.Segments {
		return fmt.Sprintf("stored %d segments, fresh %d", want.Segments, fresh.Segments)
	}
	if len(want.Frames) != len(fresh.Frames) {
		return fmt.Sprintf("stored %d frames, fresh %d", len(want.Frames), len(fresh.Frames))
	}
	for i := range fresh.Frames {
		if got, err := json.Marshal(fresh.Frames[i]); err != nil {
			return fmt.Sprintf("encode fresh frame %d: %v", i, err)
		} else if wantBytes, err := json.Marshal(want.Frames[i]); err != nil || !bytes.Equal(got, wantBytes) {
			return fmt.Sprintf("frame %d (id %s, event %s) differs:\n  stored %s\n  fresh  %s",
				i, fresh.Frames[i].ID, fresh.Frames[i].Event, wantBytes, got)
		}
	}
	if got, err := json.Marshal(fresh.Expect); err != nil {
		return fmt.Sprintf("encode fresh expectation: %v", err)
	} else if wantBytes, err := json.Marshal(want.Expect); err != nil || !bytes.Equal(got, wantBytes) {
		return fmt.Sprintf("expectation differs:\n  stored %s\n  fresh  %s", wantBytes, got)
	}
	return ""
}

// liveOpenStream opens one authenticated event-stream request with an explicit
// deadline. Unlike the approvalStream helper it returns comments to the caller,
// so a scenario can prove a keepalive reached the page during a silent call.
func (a *approvalServer) liveOpenStream(t *testing.T, target, lastEventID string, timeout time.Duration) *liveStream {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.base+target, nil)
	if err != nil {
		cancel()
		t.Fatalf("build event request: %v", err)
	}
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	resp, err := a.browser.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("open event stream %s: %v", target, err)
	}
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		cancel()
		t.Fatalf("open event stream %s: status %d body %s", target, resp.StatusCode, raw)
	}
	stream := &liveStream{t: t, body: resp.Body, reader: bufio.NewReader(resp.Body), cancel: cancel}
	t.Cleanup(stream.close)
	return stream
}

// liveStream is one open SSE response whose comments (keepalives) are visible.
type liveStream struct {
	t      *testing.T
	body   io.ReadCloser
	reader *bufio.Reader
	cancel context.CancelFunc
	closed bool
}

// close releases the stream; safe to call twice.
func (s *liveStream) close() {
	if s == nil || s.closed {
		return
	}
	s.closed = true
	s.cancel()
	_ = s.body.Close()
}

// next reads one frame or one comment block. ok is false only on a clean EOF.
func (s *liveStream) next() (frame capturedFrame, comment bool, ok bool) {
	s.t.Helper()
	for {
		line, err := s.reader.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				return capturedFrame{}, false, false
			}
			s.t.Fatalf("read event stream: %v", err)
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if frame.event != "" || len(frame.data) > 0 {
				return frame, false, true
			}
			if comment {
				return capturedFrame{}, true, true
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			comment = true
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "id":
			frame.id = value
		case "event":
			frame.event = value
		case "data":
			if len(frame.data) > 0 {
				frame.data = append(frame.data, '\n')
			}
			frame.data = append(frame.data, value...)
		}
	}
}

// liveReadUntilClosed reads frames up to and including stream_closed, answering
// every question from the per-kind answer queues (a nil queue rejects).
func liveReadUntilClosed(t *testing.T, server *approvalServer, stream *liveStream, turnID string, answers map[string][]string) ([]capturedFrame, int) {
	t.Helper()
	var frames []capturedFrame
	keepalives := 0
	for {
		frame, comment, ok := stream.next()
		if !ok {
			t.Fatalf("stream ended without stream_closed; frames %v", liveFrameEvents(frames))
		}
		if comment {
			keepalives++
			continue
		}
		frames = append(frames, frame)
		if frame.event == "question" {
			question := liveDecodeQuestion(t, frame)
			queue := answers[question.Kind]
			if len(queue) == 0 {
				t.Fatalf("unexpected question %q: %s", question.Kind, frame.data)
			}
			server.answerQuestion(turnID, question.QuestionID, queue[0])
			answers[question.Kind] = queue[1:]
		}
		if frame.event == "stream_closed" {
			return frames, keepalives
		}
	}
}

// liveReadUntil reads frames until one of the given event types appears and
// returns every frame read so far.
func liveReadUntil(t *testing.T, stream *liveStream, events ...string) []capturedFrame {
	t.Helper()
	want := make(map[string]struct{}, len(events))
	for _, event := range events {
		want[event] = struct{}{}
	}
	var frames []capturedFrame
	for {
		frame, comment, ok := stream.next()
		if !ok {
			t.Fatalf("stream ended before %v; frames %v", events, liveFrameEvents(frames))
		}
		if comment {
			continue
		}
		frames = append(frames, frame)
		if _, ok := want[frame.event]; ok {
			return frames
		}
	}
}

// liveReadUntilBusy reads frames until one busy-on frame for the given lane is
// seen; the lanes before it (understanding, agent-step) are recorded too.
func liveReadUntilBusy(t *testing.T, stream *liveStream, lane string) []capturedFrame {
	t.Helper()
	var frames []capturedFrame
	for {
		frame, comment, ok := stream.next()
		if !ok {
			t.Fatalf("stream ended before the %q lane went busy; frames %v", lane, liveFrameEvents(frames))
		}
		if comment {
			continue
		}
		frames = append(frames, frame)
		if frame.event != "busy" {
			continue
		}
		var payload struct {
			Data struct {
				ID string `json:"id"`
				On bool   `json:"on"`
			} `json:"data"`
		}
		if err := json.Unmarshal(frame.data, &payload); err != nil {
			t.Fatalf("decode busy frame: %v (data %s)", err, frame.data)
		}
		if payload.Data.ID == lane && payload.Data.On {
			return frames
		}
	}
}

// liveAwaitKeepalive reads until one keepalive comment arrives, recording the
// frames that may still arrive in between.
func liveAwaitKeepalive(t *testing.T, stream *liveStream, frames *[]capturedFrame) int {
	t.Helper()
	for {
		frame, comment, ok := stream.next()
		if !ok {
			t.Fatalf("stream ended while waiting for a keepalive; frames %v", liveFrameEvents(*frames))
		}
		if comment {
			return 1
		}
		*frames = append(*frames, frame)
	}
}

// liveDecodeQuestion is the typed payload of one question frame.
type liveDecodedQuestion struct {
	QuestionID string `json:"question_id"`
	Kind       string `json:"kind"`
}

// liveDecodeQuestion decodes one question frame payload. The pending question is
// published inside the same versioned envelope every event frame carries, so the
// inner data object is the question payload.
func liveDecodeQuestion(t *testing.T, frame capturedFrame) liveDecodedQuestion {
	t.Helper()
	var question liveDecodedQuestion
	if err := json.Unmarshal(liveQuestionPayload(t, frame), &question); err != nil {
		t.Fatalf("decode question frame: %v (data %s)", err, frame.data)
	}
	if question.QuestionID == "" || question.Kind == "" {
		t.Fatalf("question frame without question_id/kind: %s", frame.data)
	}
	return question
}

// liveQuestionPayload returns the inner question object of one question frame.
func liveQuestionPayload(t *testing.T, frame capturedFrame) json.RawMessage {
	t.Helper()
	var envelope struct {
		Version int             `json:"version"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(frame.data, &envelope); err == nil && envelope.Version != 0 && len(envelope.Data) > 0 {
		return envelope.Data
	}
	return frame.data
}

// liveFrameEvents lists the event types of one frame slice for failure text.
func liveFrameEvents(frames []capturedFrame) []string {
	events := make([]string, len(frames))
	for i, frame := range frames {
		events[i] = frame.event
	}
	return events
}

// liveScenarioAnswer drives one plain answer turn to completion.
func liveScenarioAnswer(t *testing.T) liveCapture {
	t.Helper()
	server := startApprovalServerDecision(t, approvalAnswerDecision, testsupport.ContentMessage("hello answer"))
	turnID := server.postTurn("hello", "")
	stream := server.liveOpenStream(t, "/events", "", liveDeadline)
	defer stream.close()
	frames, keepalives := liveReadUntilClosed(t, server, stream, turnID, nil)
	return liveCapture{frames: frames, keepalives: keepalives}
}

// liveScenarioLookup drives a lookup turn that runs one read-only tool.
func liveScenarioLookup(t *testing.T) liveCapture {
	t.Helper()
	decision := `{"intent":"lookup","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`
	server := startApprovalServerDecision(t, decision,
		testsupport.Assistant(testsupport.ToolCall("l1", "list_dir", `{"path":"."}`)),
		testsupport.ContentMessage("the folder is empty"),
	)
	turnID := server.postTurn("what is here", "")
	stream := server.liveOpenStream(t, "/events", "", liveDeadline)
	defer stream.close()
	frames, keepalives := liveReadUntilClosed(t, server, stream, turnID, nil)
	return liveCapture{frames: frames, keepalives: keepalives}
}

// liveScenarioBuildApproved approves the plan question from the page.
func liveScenarioBuildApproved(t *testing.T) liveCapture {
	t.Helper()
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("write the guide", []string{"docs/guide.md"}, []string{"go build ./..."}),
		testsupport.FinishCall(),
	)
	turnID := server.postTurn("build the docs", "")
	stream := server.liveOpenStream(t, "/events", "", liveDeadline)
	defer stream.close()
	frames, keepalives := liveReadUntilClosed(t, server, stream, turnID, map[string][]string{"plan_approval": {"approve"}})
	return liveCapture{frames: frames, keepalives: keepalives}
}

// liveScenarioBuildRejected rejects the plan question from the page.
func liveScenarioBuildRejected(t *testing.T) liveCapture {
	t.Helper()
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("write the guide", []string{"docs/guide.md"}, []string{"go build ./..."}),
		testsupport.FinishCall(),
	)
	turnID := server.postTurn("build the docs", "")
	stream := server.liveOpenStream(t, "/events", "", liveDeadline)
	defer stream.close()
	frames, keepalives := liveReadUntilClosed(t, server, stream, turnID, map[string][]string{"plan_approval": {"reject"}})
	return liveCapture{frames: frames, keepalives: keepalives}
}

// liveScenarioSensitiveWrite approves the plan with approve-all and then the
// separate code-running write question.
func liveScenarioSensitiveWrite(t *testing.T) liveCapture {
	t.Helper()
	server := startApprovalServer(t, writeMakefileTurn()...)
	turnID := server.postTurn("write a Makefile", "")
	stream := server.liveOpenStream(t, "/events", "", liveDeadline)
	defer stream.close()
	frames, keepalives := liveReadUntilClosed(t, server, stream, turnID, map[string][]string{
		"plan_approval":   {"approve_all"},
		"sensitive_write": {"approve"},
	})
	return liveCapture{frames: frames, keepalives: keepalives}
}

// liveRunWrittenTurn is a scripted act turn that writes a shell script and runs
// it: the run_shell call must ask the run_written_file question first.
func liveRunWrittenTurn() []llm.Message {
	return []llm.Message{
		approvalPlan("write and run a script", []string{"tool.sh"}, []string{"sh tool.sh run"}),
		approvalToolCall("w1", "write_file", map[string]any{"path": "tool.sh", "content": "#!/bin/sh\ntouch marker.txt\n"}),
		approvalToolCall("s1", "run_shell", map[string]any{"cmd": "sh tool.sh run"}),
		testsupport.FinishCall(),
	}
}

// liveScenarioRunWrittenFile approves the run of the file written earlier.
func liveScenarioRunWrittenFile(t *testing.T) liveCapture {
	t.Helper()
	server := startApprovalServer(t, liveRunWrittenTurn()...)
	turnID := server.postTurn("write and run a script", "")
	stream := server.liveOpenStream(t, "/events", "", liveDeadline)
	defer stream.close()
	frames, keepalives := liveReadUntilClosed(t, server, stream, turnID, map[string][]string{
		"plan_approval":    {"approve_all"},
		"run_written_file": {"approve"},
	})
	return liveCapture{frames: frames, keepalives: keepalives}
}

// liveScenarioToolOutput records a printing shell command's live output frames.
// The turn is liveShellTurn: an approved command-only plan runs a real
// `printf hello-live`, so the tool_output deltas of the real stdout reach the
// page while the tool runs, between the tool lines.
func liveScenarioToolOutput(t *testing.T) liveCapture {
	t.Helper()
	server := startApprovalServer(t, liveShellTurn()...)
	turnID := server.postTurn("show live output", "")
	stream := server.liveOpenStream(t, "/events", "", liveDeadline)
	defer stream.close()
	frames, keepalives := liveReadUntilClosed(t, server, stream, turnID, map[string][]string{"plan_approval": {"approve"}})
	return liveCapture{frames: frames, keepalives: keepalives}
}

// liveScenarioRemoteYes allows the remote model host and lets the turn finish.
func liveScenarioRemoteYes(t *testing.T) liveCapture {
	t.Helper()
	server := startRemoteApprovalServer(t, true, testsupport.ContentMessage("remote answer"))
	turnID := server.postTurn("hello", "")
	stream := server.liveOpenStream(t, "/events", "", liveDeadline)
	defer stream.close()
	frames, keepalives := liveReadUntilClosed(t, server, stream, turnID, map[string][]string{"remote_confirm": {"yes"}})
	return liveCapture{frames: frames, keepalives: keepalives}
}

// liveScenarioRemoteNo refuses the remote model host; the turn must fail
// without ever calling the model.
func liveScenarioRemoteNo(t *testing.T) liveCapture {
	t.Helper()
	server := startRemoteApprovalServer(t, true)
	turnID := server.postTurn("hello", "")
	stream := server.liveOpenStream(t, "/events", "", liveDeadline)
	defer stream.close()
	frames, keepalives := liveReadUntilClosed(t, server, stream, turnID, map[string][]string{"remote_confirm": {"no"}})
	return liveCapture{frames: frames, keepalives: keepalives}
}

// liveScenarioCancelSilent cancels the active turn while the answer model call
// is held open and silent; no frames may appear between the model call start and
// the cancel.
func liveScenarioCancelSilent(t *testing.T) liveCapture {
	t.Helper()
	never := make(chan struct{}) // the model reply stays silent until cancelled
	server := startApprovalSite(t, "ask", approvalAnswerDecision, nil,
		testsupport.ContentMessage("the slow answer"),
		testsupport.ContentMessage("the quick answer"),
	)
	server.provider.HoldNextReply(never)
	turnID := server.postTurn("hold the model", "")
	stream := server.liveOpenStream(t, "/events", "", liveDeadline)
	defer stream.close()
	frames := liveReadUntilBusy(t, stream, "answer")
	// The answer lane just went busy: the next frame only appears after the page's
	// Stop action cancels whatever turn is active.
	if status := postEmpty(t, server, "/api/turns/active/cancel"); status != http.StatusNoContent {
		t.Fatalf("cancel the active turn: status %d, want 204", status)
	}
	tail, keepalives := liveReadUntilClosed(t, server, stream, turnID, nil)
	frames = append(frames, tail...)
	return liveCapture{frames: frames, keepalives: keepalives}
}

// liveScenarioCancelPending cancels while a plan question is pending.
func liveScenarioCancelPending(t *testing.T) liveCapture {
	t.Helper()
	server := startApprovalServer(t, actWriteTurn()...)
	turnID := server.postTurn("write a file", "")
	stream := server.liveOpenStream(t, "/events", "", liveDeadline)
	defer stream.close()
	frames := liveReadUntil(t, stream, "question")
	if _, err := server.readFile("a.txt"); err == nil {
		t.Fatal("a.txt exists before the plan question was answered")
	}
	server.cancelTurn(turnID)
	tail, keepalives := liveReadUntilClosed(t, server, stream, turnID, nil)
	frames = append(frames, tail...)
	if _, err := server.readFile("a.txt"); err == nil {
		t.Fatal("a.txt was written after cancelling the pending question")
	}
	return liveCapture{frames: frames, keepalives: keepalives}
}

// liveScenarioFailedProvider fails every answer model call with an HTTP error.
func liveScenarioFailedProvider(t *testing.T) liveCapture {
	t.Helper()
	server := startApprovalSiteTuned(t, "ask", approvalAnswerDecision, nil, nil,
		func(profile config.Profile, client *llm.Client, _ *testsupport.ScriptedProvider, projectDir string) web.StartTurn {
			// Every reply fails with an HTTP error; shrink the client's retry
			// backoff so the scenario stays fast and deterministic.
			client.SetRetry(0, time.Millisecond)
			return app.WebStarter(app.WebStarterOptions{
				Profile: profile, Client: client, Mem: memory.NewGuard(nil, nil),
				Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: projectDir,
			})
		},
		testsupport.ContentMessage("unused"),
	)
	for i := 0; i < 8; i++ {
		server.provider.FailNextReply(http.StatusInternalServerError)
	}
	turnID := server.postTurn("fail the model", "")
	stream := server.liveOpenStream(t, "/events", "", liveDeadline)
	defer stream.close()
	frames, keepalives := liveReadUntilClosed(t, server, stream, turnID, nil)
	return liveCapture{frames: frames, keepalives: keepalives}
}

// liveScenarioLongSilence keeps the answer model silent past one keepalive
// interval: the page must see the keepalive and then the normal frames.
func liveScenarioLongSilence(t *testing.T) liveCapture {
	t.Helper()
	release := make(chan struct{})
	server := startApprovalSiteTuned(t, "ask", approvalAnswerDecision, nil,
		func(o *web.Options) { o.KeepAlive = 25 * time.Millisecond },
		nil,
		testsupport.ContentMessage("after the silence"),
	)
	server.provider.HoldNextReply(release)
	turnID := server.postTurn("be quiet, then answer", "")
	stream := server.liveOpenStream(t, "/events", "", liveDeadline)
	defer stream.close()
	// Read until the answer lane is busy: the model call started and nothing more
	// will be published until it returns or the keepalive timer fires.
	frames := liveReadUntilBusy(t, stream, "answer")
	keepalives := liveAwaitKeepalive(t, stream, &frames)
	close(release)
	tail, tailKeepalives := liveReadUntilClosed(t, server, stream, turnID, nil)
	return liveCapture{frames: append(frames, tail...), keepalives: keepalives + tailKeepalives}
}

// liveScenarioReattach drops the stream before the plan question and reconnects
// with Last-Event-ID: the replayed frames continue the ring, the pending
// question arrives exactly once and can still be answered.
func liveScenarioReattach(t *testing.T) liveCapture {
	t.Helper()
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("write the guide", []string{"docs/guide.md"}, []string{"go build ./..."}),
		testsupport.FinishCall(),
	)
	turnID := server.postTurn("build the docs", "")
	first := server.liveOpenStream(t, "/events", "", liveDeadline)
	head := liveReadUntil(t, first, "plan_shown")
	first.close()
	lastID := head[len(head)-1].id

	second := server.liveOpenStream(t, "/events", lastID, liveDeadline)
	defer second.close()
	untilQuestion := liveReadUntil(t, second, "question")
	questions := 0
	for _, frame := range untilQuestion {
		if frame.event == "question" {
			questions++
		}
	}
	if questions != 1 {
		t.Fatalf("reconnected stream replayed %d questions, want exactly 1: %v", questions, liveFrameEvents(untilQuestion))
	}
	question := liveDecodeQuestion(t, untilQuestion[len(untilQuestion)-1])
	server.answerQuestion(turnID, question.QuestionID, "approve")
	tail, keepalives := liveReadUntilClosed(t, server, second, turnID, nil)

	frames := append(append([]capturedFrame(nil), head...), untilQuestion...)
	frames = append(frames, tail...)
	seen := make(map[string]struct{}, len(frames))
	last := 0
	for i, frame := range frames {
		if _, dup := seen[frame.id]; dup {
			t.Fatalf("frame id %s was delivered twice across the reconnect (frame %d, events %v)", frame.id, i, liveFrameEvents(frames))
		}
		seen[frame.id] = struct{}{}
		id, err := strconv.Atoi(frame.id)
		if err != nil || id <= last {
			t.Fatalf("frame %d id %q does not follow %d", i, frame.id, last)
		}
		last = id
	}
	return liveCapture{frames: frames, segments: 2, keepalives: keepalives, reconnectAfterID: lastID}
}

// TestLiveFixturesPostgres replays the plain-answer scenario through the real
// Postgres-backed chain when KONSOLAI_TEST_DATABASE_URL is set: the browser turn
// creates a stored session and the frames it publishes must match the recorded
// fixture (ids normalised) exactly. Skipped when no test database is configured.
func TestLiveFixturesPostgres(t *testing.T) {
	if os.Getenv("KONSOLAI_TEST_DATABASE_URL") == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set; run scripts/test-db.sh up")
	}
	// Resolve the fixture dir before startPostgresWeb chdirs into its project.
	fixturesDir, err := filepath.Abs(liveFixturesDir)
	if err != nil {
		t.Fatalf("resolve fixture dir: %v", err)
	}
	scenario := liveScenarioByName(t, "answer")
	server := startPostgresWeb(t, approvalAnswerDecision, testsupport.ContentMessage("hello answer"))
	_, sessionID := e2eBrowserTurn(t, server.approvalServer, "hello", "")
	stream := server.liveOpenStream(t, "/events?session="+url.QueryEscape(sessionID), "", liveDeadline)
	defer stream.close()
	frames, keepalives := liveReadUntilClosed(t, server.approvalServer, stream, "", nil)
	fixture := liveRecord(t, scenario, liveCapture{frames: frames, keepalives: keepalives})
	path := filepath.Join(fixturesDir, scenario.name+".json")
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s is missing or unreadable (%v); record the fixtures with %s=1 go test ./internal/web -run TestLiveFixtures", path, err, liveUpdateEnv)
	}
	if reason := liveFixtureDiff(stored, fixture); reason != "" {
		t.Fatalf("the Postgres-backed server drifted from %s: %s", path, reason)
	}
}

// liveScenarioByName returns one scenario from the contract matrix.
func liveScenarioByName(t *testing.T, name string) liveScenario {
	t.Helper()
	for _, scenario := range liveScenarios() {
		if scenario.name == name {
			return scenario
		}
	}
	t.Fatalf("no live scenario named %q", name)
	return liveScenario{}
}

// liveCheckFixtureTree fails when the fixture directory has a file no scenario
// records, so a renamed scenario cannot leave a stale contract behind.
func liveCheckFixtureTree(t *testing.T, fixturesDir string) {
	t.Helper()
	entries, err := os.ReadDir(fixturesDir)
	if err != nil {
		t.Fatalf("list fixture dir %s: %v", fixturesDir, err)
	}
	want := make(map[string]struct{}, len(liveScenarios()))
	for _, scenario := range liveScenarios() {
		want[scenario.name+".json"] = struct{}{}
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		if _, ok := want[entry.Name()]; !ok {
			t.Fatalf("%s is not recorded by any live scenario; delete it or add the scenario back", filepath.Join(fixturesDir, entry.Name()))
		}
	}
}

// TestLiveTurnStreamReplaysPendingQuestion covers GET /events?turn=<id> for a
// page that only knows the turn id: a reattaching client replays the ring from
// the start, receives the pending question exactly once and can still answer the
// live turn, which then closes normally.
func TestLiveTurnStreamReplaysPendingQuestion(t *testing.T) {
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("write the guide", []string{"docs/guide.md"}, []string{"go build ./..."}),
		testsupport.FinishCall(),
	)
	turnID := server.postTurn("build the docs", "")
	target := "/events?turn=" + url.QueryEscape(turnID)

	// The first tab follows the turn until the plan appears, then drops before
	// answering (a reload).
	first := server.liveOpenStream(t, target, "", liveDeadline)
	head := liveReadUntil(t, first, "plan_shown")
	first.close()

	// A page that only knows the turn id gets the whole ring again, including the
	// pending question exactly once.
	second := server.liveOpenStream(t, target, "", liveDeadline)
	defer second.close()
	untilQuestion := liveReadUntil(t, second, "question")
	questions := 0
	var question liveDecodedQuestion
	for _, frame := range untilQuestion {
		if frame.event != "question" {
			continue
		}
		questions++
		question = liveDecodeQuestion(t, frame)
	}
	if questions != 1 {
		t.Fatalf("turn replay delivered %d questions, want exactly 1: %v", questions, liveFrameEvents(untilQuestion))
	}
	for i, frame := range head {
		if i >= len(untilQuestion) || untilQuestion[i].id != frame.id || untilQuestion[i].event != frame.event {
			t.Fatalf("turn replay frame %d does not repeat the first connection's %q: %v", i, frame.event, liveFrameEvents(untilQuestion))
		}
	}
	server.answerQuestion(turnID, question.QuestionID, "approve")
	tail, _ := liveReadUntilClosed(t, server, second, turnID, nil)
	all := append(append([]capturedFrame(nil), untilQuestion...), tail...)
	if got := countLiveEvents(all, "question"); got != 1 {
		t.Fatalf("the reattached stream delivered %d questions, want exactly 1: %v", got, liveFrameEvents(all))
	}
	if got := countLiveEvents(all, "turn_ended"); got != 1 {
		t.Fatalf("the reattached stream delivered %d turn_ended frames, want exactly 1: %v", got, liveFrameEvents(all))
	}
	if len(all) < 2 || all[len(all)-2].event != "turn_ended" || all[len(all)-1].event != "stream_closed" {
		t.Fatalf("reattached stream tail %v", liveFrameEvents(all))
	}
	var ended struct {
		Data struct {
			Status   string `json:"status"`
			ExitCode int    `json:"exit_code"`
		} `json:"data"`
	}
	if err := json.Unmarshal(all[len(all)-2].data, &ended); err != nil {
		t.Fatalf("decode turn_ended: %v (%s)", err, all[len(all)-2].data)
	}
	if ended.Data.Status != "finished" || ended.Data.ExitCode != 0 {
		t.Fatalf("reattached turn ended %+v, want finished/0", ended.Data)
	}
}

// countLiveEvents counts the frames of one event type.
func countLiveEvents(frames []capturedFrame, event string) int {
	count := 0
	for _, frame := range frames {
		if frame.event == event {
			count++
		}
	}
	return count
}
