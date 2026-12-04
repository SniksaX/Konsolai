package web_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// WEB-22 Track T: the R8 multi-turn contract, written from docs/web-api.md and
// kept tolerant until S1 merges. The running server still answers a single-turn
// 204 idle and refuses the second turn with the process-wide 409, so each test
// detects that exact old behaviour and skips with a clear reason; after S1 the
// same assertions run unchanged. The recorded active-turns page fixture is added
// once the multi-turn API lands (the recorder needs two concurrent turns).

// r22HoldReplies arms one held content reply and returns the release channel and
// a cleanup that releases it exactly once.
func r22HoldReplies(t *testing.T, server *approvalServer, count int) []chan struct{} {
	t.Helper()
	releases := make([]chan struct{}, 0, count)
	for i := 0; i < count; i++ {
		release := make(chan struct{})
		server.provider.HoldNextReply(release)
		releases = append(releases, release)
	}
	t.Cleanup(func() {
		for _, release := range releases {
			closeOnce(release)
		}
	})
	return releases
}

// closeOnce closes a release channel unless it is already closed.
func closeOnce(release chan struct{}) {
	defer func() { _ = recover() }()
	close(release)
}

// r22PostRawTurn POSTs one raw turn body and returns the status and body.
func r22PostRawTurn(t *testing.T, server *approvalServer, body string) (int, []byte) {
	t.Helper()
	status, _, raw := r22Do(t, server, http.MethodPost, "/api/turns", []byte(body))
	return status, raw
}

// r22SkipWhenSingleTurn skips when the server still runs the pre-S1 single-turn
// contract: GET idle answers 204 and a second turn answers the process-wide 409.
func r22SkipWhenSingleTurn(t *testing.T, status int, raw []byte) {
	t.Helper()
	if status == http.StatusConflict && strings.Contains(string(raw), "one turn is active in this process") {
		t.Skip("S1 multi-turn API is not merged into the running dev server yet (process-wide 409)")
	}
}

// TestR22ActiveTurnsIdleList pins the idle list shape after S1: 200 with an
// empty turns array (the pre-S1 server answers 204).
func TestR22ActiveTurnsIdleList(t *testing.T) {
	server := startApprovalServer(t)
	status, contentType, raw := r22Do(t, server, http.MethodGet, "/api/turns/active", nil)
	if status == http.StatusNoContent {
		t.Skip("S1 multi-turn API is not merged into the running dev server yet (GET /api/turns/active still answers 204 idle)")
	}
	if status != http.StatusOK || !strings.Contains(contentType, "application/json") {
		t.Fatalf("GET /api/turns/active: %d %q %s", status, contentType, raw)
	}
	body := r22JSON(t, raw)
	turns, ok := body["turns"].([]any)
	if !ok || len(turns) != 0 {
		t.Fatalf("idle turns %v (%s)", body["turns"], raw)
	}
}

// TestR22ActiveTurnsTwoSessionsAndCancelAll starts one held turn in each of two
// workspaces, pins the list shape (turn ids, session ids, workspaces), then
// cancels everything through POST /api/turns/active/cancel and asserts both
// streams end aborted and the list becomes empty.
func TestR22ActiveTurnsTwoSessionsAndCancelAll(t *testing.T) {
	server := startApprovalServerDecision(t, approvalAnswerDecision,
		testsupport.ContentMessage("held one"),
		testsupport.ContentMessage("held two"),
	)
	r22HoldReplies(t, server, 2)
	wsOne := filepath.Join(server.projectDir, "workspace-one")
	wsTwo := filepath.Join(server.projectDir, "workspace-two")
	for _, dir := range []string{wsOne, wsTwo} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bodyOne := fmt.Sprintf(`{"text":"turn one","workspace":%q}`, wsOne)
	status, raw := r22PostRawTurn(t, server, bodyOne)
	r22SkipWhenSingleTurn(t, status, raw)
	if status != http.StatusCreated {
		t.Fatalf("first turn: %d %s", status, raw)
	}
	first := r22JSON(t, raw)
	firstTurn, _ := first["turn_id"].(string)
	firstSession, _ := first["session_id"].(string)
	bodyTwo := fmt.Sprintf(`{"text":"turn two","workspace":%q}`, wsTwo)
	status, raw = r22PostRawTurn(t, server, bodyTwo)
	r22SkipWhenSingleTurn(t, status, raw)
	if status != http.StatusCreated {
		t.Fatalf("second turn: %d %s", status, raw)
	}
	second := r22JSON(t, raw)
	secondTurn, _ := second["turn_id"].(string)
	secondSession, _ := second["session_id"].(string)
	if firstTurn == "" || firstSession == "" || secondTurn == "" || secondSession == "" || firstSession == secondSession {
		t.Fatalf("two-turn ids first=%v/%v second=%v/%v", firstTurn, firstSession, secondTurn, secondSession)
	}

	// Open both streams before cancelling so the abort end frames are recorded.
	streamOne := server.openEventsForTurn(firstTurn)
	streamTwo := server.openEventsForTurn(secondTurn)
	r22WaitForTurn(t, server, firstTurn, 5*time.Second)

	status, contentType, raw := r22Do(t, server, http.MethodGet, "/api/turns/active", nil)
	if status != http.StatusOK || !strings.Contains(contentType, "application/json") {
		t.Fatalf("GET /api/turns/active: %d %q %s", status, contentType, raw)
	}
	turns, _ := r22JSON(t, raw)["turns"].([]any)
	if len(turns) != 2 {
		t.Fatalf("active turns %d, want 2 (%s)", len(turns), raw)
	}
	workspaces := map[string]bool{}
	for _, item := range turns {
		turn, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("active turn row %T", item)
		}
		for _, field := range []string{"turn_id", "session_id", "workspace", "status"} {
			if turn[field] == nil {
				t.Fatalf("active turn row misses %q: %v", field, turn)
			}
		}
		workspaces[fmt.Sprint(turn["workspace"])] = true
	}
	if !workspaces[wsOne] || !workspaces[wsTwo] {
		t.Fatalf("active turn workspaces %v, want %q and %q", workspaces, wsOne, wsTwo)
	}

	// Cancel every turn in the process.
	status, _, raw = r22Do(t, server, http.MethodPost, "/api/turns/active/cancel", nil)
	if status != http.StatusNoContent {
		t.Fatalf("cancel all: %d %s", status, raw)
	}
	for name, stream := range map[string]*approvalStream{"first": streamOne, "second": streamTwo} {
		frames := stream.collectUntilClosed()
		found := false
		for _, frame := range frames {
			if frame.Type != "turn_ended" {
				continue
			}
			found = true
			var envelope struct {
				Data struct {
					Status   string `json:"status"`
					ExitCode int    `json:"exit_code"`
				} `json:"data"`
			}
			if err := json.Unmarshal(frame.Data, &envelope); err != nil {
				t.Fatalf("%s stream turn_ended: %v", name, err)
			}
			if envelope.Data.Status != "aborted" || envelope.Data.ExitCode != 130 {
				t.Fatalf("%s stream ended %+v, want aborted/130", name, envelope.Data)
			}
		}
		if !found {
			t.Fatalf("%s stream has no turn_ended: %v", name, frames)
		}
	}
	r22WaitIdle(t, server, 5*time.Second)
	status, _, raw = r22Do(t, server, http.MethodGet, "/api/turns/active", nil)
	if status != http.StatusOK {
		t.Fatalf("idle after cancel: %d %s", status, raw)
	}
	if turns, _ := r22JSON(t, raw)["turns"].([]any); len(turns) != 0 {
		t.Fatalf("turns after cancel %v (%s)", turns, raw)
	}
}

// TestR22ActiveTurnsSameSessionBusy pins the same-session 409: a second turn with
// the same session_id is refused with the session-scoped busy message.
func TestR22ActiveTurnsSameSessionBusy(t *testing.T) {
	server := startApprovalServerDecision(t, approvalAnswerDecision, testsupport.ContentMessage("held"))
	r22HoldReplies(t, server, 1)
	status, raw := r22PostRawTurn(t, server, `{"text":"first turn"}`)
	r22SkipWhenSingleTurn(t, status, raw)
	if status != http.StatusCreated {
		t.Fatalf("first turn: %d %s", status, raw)
	}
	first := r22JSON(t, raw)
	sessionID, _ := first["session_id"].(string)
	turnID, _ := first["turn_id"].(string)
	r22WaitForTurn(t, server, turnID, 5*time.Second)

	status, raw = r22PostRawTurn(t, server, fmt.Sprintf(`{"text":"second turn","session_id":%q}`, sessionID))
	if status == http.StatusConflict && strings.Contains(string(raw), "one turn is active in this process") {
		t.Skip("S1 same-session 409 message is not merged into the running dev server yet")
	}
	if status != http.StatusConflict {
		t.Fatalf("same-session second turn: %d %s", status, raw)
	}
	errorBody, _ := r22JSON(t, raw)["error"].(map[string]any)
	if errorBody["code"] != "busy" {
		t.Fatalf("same-session busy code %v (%s)", errorBody["code"], raw)
	}
	if !strings.Contains(fmt.Sprint(errorBody["message"]), "a turn is running in this session") {
		t.Fatalf("same-session busy message %v", errorBody["message"])
	}
}

// TestR22ActiveTurnsProcessCap pins the process cap: with the default cap (4)
// running turns, the next turn answers 429 with Retry-After and the busy shape.
func TestR22ActiveTurnsProcessCap(t *testing.T) {
	replies := make([]interface{ String() string }, 0)
	_ = replies
	server := startApprovalServerDecision(t, approvalAnswerDecision,
		testsupport.ContentMessage("held 1"),
		testsupport.ContentMessage("held 2"),
		testsupport.ContentMessage("held 3"),
		testsupport.ContentMessage("held 4"),
	)
	r22HoldReplies(t, server, 4)
	turnIDs := make([]string, 0, 4)
	for index := 0; index < 4; index++ {
		status, raw := r22PostRawTurn(t, server, fmt.Sprintf(`{"text":"held turn %d"}`, index+1))
		r22SkipWhenSingleTurn(t, status, raw)
		if status != http.StatusCreated {
			t.Fatalf("turn %d below the cap: %d %s", index+1, status, raw)
		}
		turnIDs = append(turnIDs, fmt.Sprint(r22JSON(t, raw)["turn_id"]))
	}
	// The cap is four by contract: the fifth turn is refused with 429.
	status, raw := r22PostRawTurn(t, server, `{"text":"over the cap"}`)
	if status != http.StatusTooManyRequests {
		t.Fatalf("turn above the process cap: %d %s, want 429", status, raw)
	}
	errorBody, _ := r22JSON(t, raw)["error"].(map[string]any)
	if errorBody["code"] != "busy" || !strings.Contains(fmt.Sprint(errorBody["message"]), "too many turns are running in this process") {
		t.Fatalf("cap refusal %v (%s)", errorBody, raw)
	}
	// Stop everything through the process-wide cancel.
	if status, _, raw := r22Do(t, server, http.MethodPost, "/api/turns/active/cancel", nil); status != http.StatusNoContent {
		t.Fatalf("cancel all after the cap: %d %s", status, raw)
	}
	r22WaitIdle(t, server, scaledTestTimeout(10*time.Second))
	for _, turnID := range turnIDs {
		if turnID != "" {
			_ = server.openEventsForTurn(turnID).collectUntilClosed()
		}
	}
}

// TestR22ActiveTurnsPerTurnCancel pins the named cancel: one turn ends aborted,
// the other keeps running, and the list still reports it.
func TestR22ActiveTurnsPerTurnCancel(t *testing.T) {
	server := startApprovalServerDecision(t, approvalAnswerDecision,
		testsupport.ContentMessage("held one"),
		testsupport.ContentMessage("held two"),
	)
	r22HoldReplies(t, server, 2)
	status, raw := r22PostRawTurn(t, server, `{"text":"turn one"}`)
	r22SkipWhenSingleTurn(t, status, raw)
	if status != http.StatusCreated {
		t.Fatalf("first turn: %d %s", status, raw)
	}
	first := r22JSON(t, raw)
	firstTurn, _ := first["turn_id"].(string)
	status, raw = r22PostRawTurn(t, server, `{"text":"turn two"}`)
	r22SkipWhenSingleTurn(t, status, raw)
	if status != http.StatusCreated {
		t.Fatalf("second turn: %d %s", status, raw)
	}
	second := r22JSON(t, raw)
	secondTurn, _ := second["turn_id"].(string)
	firstStream := server.openEventsForTurn(firstTurn)
	secondStream := server.openEventsForTurn(secondTurn)
	r22WaitForTurn(t, server, firstTurn, 5*time.Second)

	status, _, raw = r22Do(t, server, http.MethodPost, "/api/turns/"+firstTurn+"/cancel", nil)
	if status != http.StatusNoContent {
		t.Fatalf("cancel one turn: %d %s", status, raw)
	}
	firstFrames := firstStream.collectUntilClosed()
	if !r22HasAbortedEnd(t, firstFrames) {
		t.Fatalf("the cancelled turn did not end aborted: %v", firstFrames)
	}
	// The other turn still runs and is still listed.
	status, _, raw = r22Do(t, server, http.MethodGet, "/api/turns/active", nil)
	if status != http.StatusOK {
		t.Fatalf("active after one cancel: %d %s", status, raw)
	}
	turns, _ := r22JSON(t, raw)["turns"].([]any)
	if len(turns) != 1 || fmt.Sprint(turns[0].(map[string]any)["turn_id"]) != secondTurn {
		t.Fatalf("active turns after one cancel %v (%s)", turns, raw)
	}
	if status, _, raw := r22Do(t, server, http.MethodPost, "/api/turns/active/cancel", nil); status != http.StatusNoContent {
		t.Fatalf("cancel all: %d %s", status, raw)
	}
	if !r22HasAbortedEnd(t, secondStream.collectUntilClosed()) {
		t.Fatalf("the second turn was not aborted by the process-wide cancel")
	}
}

// r22HasAbortedEnd reports whether one live stream ended aborted/130.
func r22HasAbortedEnd(t *testing.T, frames []approvalFrame) bool {
	t.Helper()
	for _, frame := range frames {
		if frame.Type != "turn_ended" {
			continue
		}
		var envelope struct {
			Data struct {
				Status   string `json:"status"`
				ExitCode int    `json:"exit_code"`
			} `json:"data"`
		}
		if err := json.Unmarshal(frame.Data, &envelope); err != nil {
			t.Fatalf("decode turn_ended: %v", err)
		}
		return envelope.Data.Status == "aborted" && envelope.Data.ExitCode == 130
	}
	return false
}
