package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// controlledStart is a turn starter a test drives: it publishes a couple of
// frames, then blocks until the test releases it or the turn is cancelled.
type controlledStart struct {
	started chan struct{}
	release chan struct{}
}

// start is the web.StartTurn the controlled server uses.
func (c *controlledStart) start() web.StartTurn {
	return func(ctx context.Context, _ web.TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
		sink.Emit(event.TurnStarted{})
		sink.Emit(event.TextDelta{Text: "working"})
		select {
		case c.started <- struct{}{}:
		default:
		}
		select {
		case <-c.release:
			return turn.Result{ExitCode: 0}
		case <-ctx.Done():
			return turn.Result{ExitCode: 130}
		}
	}
}

// startControlledServer builds the real server whose turn stays running until
// the test releases it.
func startControlledServer(t *testing.T) (*approvalServer, *controlledStart) {
	t.Helper()
	ctrl := &controlledStart{started: make(chan struct{}, 1), release: make(chan struct{})}
	server := startApprovalSite(t, "ask", approvalActDecision,
		func(_ config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, _ string) web.StartTurn {
			return ctrl.start()
		})
	return server, ctrl
}

// TestActiveTurnIdleAndRunning covers the discovery route: idle is 200 with an
// empty list and an empty bootstrap field, and a running turn reports its ids,
// status, start time, intent, model, pending question and last event id in both
// /api/turns/active and the bootstrap.
func TestActiveTurnIdleAndRunning(t *testing.T) {
	server, ctrl := startControlledServer(t)

	if turns := server.getActiveTurns(); len(turns) != 0 {
		t.Fatalf("idle active turns = %+v, want empty", turns)
	}
	if active := bootstrapActiveTurns(t, server.bootstrapBody()); len(active) != 0 {
		t.Fatalf("idle bootstrap active_turns = %v, want empty", active)
	}

	turnID, sessionID := server.postTurnIDs("hello", "build")
	select {
	case <-ctrl.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn never started")
	}
	stream := server.openEvents()
	defer stream.close()

	turns := server.getActiveTurns()
	if len(turns) != 1 {
		t.Fatalf("%d active turns, want 1: %+v", len(turns), turns)
	}
	active := turns[0]
	if active.TurnID != turnID || active.SessionID != sessionID {
		t.Fatalf("active turn ids %q/%q, want %q/%q", active.TurnID, active.SessionID, turnID, sessionID)
	}
	if active.Workspace != server.projectDir {
		t.Fatalf("active turn workspace %q, want %q", active.Workspace, server.projectDir)
	}
	if active.Status != "running" {
		t.Fatalf("active turn status %q, want running", active.Status)
	}
	if _, err := time.Parse(time.RFC3339, active.StartedAt); err != nil {
		t.Fatalf("started_at %q is not RFC3339: %v", active.StartedAt, err)
	}
	if active.Intent != "build" {
		t.Fatalf("active turn intent %q, want build", active.Intent)
	}
	if active.Model != "test" {
		t.Fatalf("active turn model %q, want test", active.Model)
	}
	if active.PendingQuestion != nil {
		t.Fatalf("active turn pending_question = %s, want null", active.PendingQuestion)
	}
	if active.LastEventID < 2 {
		t.Fatalf("active turn last_event_id %d, want >= 2", active.LastEventID)
	}
	if active.ModelState.Phase != "waiting_first_token" || active.ModelState.Tokens != 0 {
		t.Fatalf("active turn model_state %+v", active.ModelState)
	}
	if active.RunningTools == nil || len(active.RunningTools) != 0 {
		t.Fatalf("active turn running_tools %+v, want []", active.RunningTools)
	}

	bootstrap := bootstrapActiveTurns(t, server.bootstrapBody())
	if len(bootstrap) != 1 || bootstrap[0]["turn_id"] != turnID || bootstrap[0]["session_id"] != sessionID {
		t.Fatalf("bootstrap active_turns %v, want turn %q session %q", bootstrap, turnID, sessionID)
	}

	detail := server.sessionDetail(sessionID)
	owned := activeTurnOf(t, detail)
	if owned == nil || owned["turn_id"] != turnID {
		t.Fatalf("session detail active_turn %v, want turn %q", owned, turnID)
	}
	otherID, err := server.sessions.CreateSession(context.Background(), store.NewSession{
		Profile: "web-approval", CWD: server.projectDir, Mode: "answer", Model: "test", Title: "other",
	})
	if err != nil {
		t.Fatal(err)
	}
	if other := activeTurnOf(t, server.sessionDetail(otherID)); other != nil {
		t.Fatalf("another session reports an active turn: %v", other)
	}

	close(ctrl.release)
	tail := stream.collectUntilClosed()
	assertTurnEnd(t, tail, 0, "finished")
	server.requireNoActiveTurns()
	if active := bootstrapActiveTurns(t, server.bootstrapBody()); len(active) != 0 {
		t.Fatalf("bootstrap active_turns after the end = %v, want empty", active)
	}
}

// TestActiveTurnPendingQuestion covers the pending_question field: it carries
// the same object as the SSE question data while the turn waits, and every
// discovery view is empty again once the turn ends.
func TestActiveTurnPendingQuestion(t *testing.T) {
	server := startApprovalServer(t, actWriteTurn()...)
	turnID, sessionID := server.postTurnIDs("write a file", "")
	stream := server.openEvents()
	defer stream.close()
	_, frame := stream.collectUntilQuestion()
	question := frame.question(t)

	active := server.activeTurnFor(turnID)
	if active == nil {
		t.Fatalf("turn %s is not in the active list", turnID)
	}
	if active.SessionID != sessionID {
		t.Fatalf("active turn session %q, want %q", active.SessionID, sessionID)
	}
	if len(active.PendingQuestion) == 0 || string(active.PendingQuestion) == "null" {
		t.Fatalf("active turn pending_question = %s, want the pending question", active.PendingQuestion)
	}
	var pending approvalQuestion
	if err := json.Unmarshal(active.PendingQuestion, &pending); err != nil {
		t.Fatalf("decode pending_question: %v (%s)", err, active.PendingQuestion)
	}
	if pending.QuestionID != question.QuestionID || pending.Kind != question.Kind || len(pending.Choices) == 0 {
		t.Fatalf("pending_question %+v does not match the stream question %+v", pending, question)
	}
	if active.LastEventID == 0 {
		t.Fatal("active turn last_event_id is 0 with a question frame published")
	}

	// A reattaching client that only knows the turn id rebuilds the pending
	// question exactly once from the start of the ring, then the same answer
	// still settles the turn.
	reattached := server.openEventsForTurn(turnID)
	defer reattached.close()
	replayFrames, replayFrame := reattached.collectUntilQuestion()
	if got := questionCount(replayFrames); got != 1 {
		t.Fatalf("turn replay delivered %d questions, want 1: %v", got, frameTypes(replayFrames))
	}
	if replayFrame.question(t).QuestionID != question.QuestionID {
		t.Fatal("turn replay delivered a different question")
	}

	server.answerQuestion(turnID, question.QuestionID, "approve")
	tail := stream.collectUntilClosed()
	assertTurnEnd(t, tail, 0, "finished")
	reattachedTail := reattached.collectUntilClosed()
	assertTurnEnd(t, reattachedTail, 0, "finished")
	server.requireNoActiveTurns()
	if active := activeTurnOf(t, server.sessionDetail(sessionID)); active != nil {
		t.Fatalf("session active_turn after the end = %v, want null", active)
	}
}

// TestEventsTurnFilter covers the turn-scoped event stream: an unknown turn id
// is idle (204) instead of silently streaming another active turn, and the
// named turn replays from its first frame, including the pending question once.
func TestEventsTurnFilter(t *testing.T) {
	server, ctrl := startControlledServer(t)
	turnID, _ := server.postTurnIDs("hello", "")
	select {
	case <-ctrl.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn never started")
	}
	if status := server.getBounded("/events?turn=not-a-turn"); status != http.StatusNoContent {
		t.Fatalf("unknown turn stream: status %d, want 204", status)
	}

	stream := server.openEventsForTurn(turnID)
	first, ok := stream.next()
	if !ok || first.Type != "turn_started" {
		t.Fatalf("first frame of the turn stream %q (ok %v), want turn_started", first.Type, ok)
	}
	close(ctrl.release)
	tail := stream.collectUntilClosed()
	assertTurnEnd(t, tail, 0, "finished")
	stream.close()

	// The finished turn replays from the start, not from the tail.
	replay := server.openEventsForTurn(turnID)
	defer replay.close()
	frames := replay.collectUntilClosed()
	if len(frames) < 3 || frames[0].Type != "turn_started" {
		t.Fatalf("replayed frames %v, want turn_started first", frameTypes(frames))
	}
	if !strings.HasSuffix(frames[len(frames)-1].Type, "stream_closed") {
		t.Fatalf("replayed frames %v, want stream_closed last", frameTypes(frames))
	}
	started := 0
	for _, f := range frames {
		if f.Type == "turn_started" {
			started++
		}
	}
	if started != 1 {
		t.Fatalf("replayed %d turn_started frames, want 1: %v", started, frameTypes(frames))
	}
}

// TestActiveTurnSecurity pins the same token/cookie/Host/Origin/method checks
// every other API route has on the discovery route.
func TestActiveTurnSecurity(t *testing.T) {
	server, ctrl := startControlledServer(t)
	turnID, _ := server.postTurnIDs("hello", "")
	select {
	case <-ctrl.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn never started")
	}
	defer close(ctrl.release)

	anonymous := &http.Client{}
	resp, err := anonymous.Get(server.base + "/api/turns/active")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-cookie active turn: status %d, want 401", resp.StatusCode)
	}

	badOrigin, err := http.NewRequest(http.MethodGet, server.base+"/api/turns/active", nil)
	if err != nil {
		t.Fatal(err)
	}
	badOrigin.Header.Set("Origin", "http://evil.example")
	resp, err = server.browser.Do(badOrigin)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bad-origin active turn: status %d, want 403", resp.StatusCode)
	}

	badHost, err := http.NewRequest(http.MethodGet, server.base+"/api/turns/active", nil)
	if err != nil {
		t.Fatal(err)
	}
	badHost.Host = "evil.example:1"
	resp, err = server.browser.Do(badHost)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bad-host active turn: status %d, want 403", resp.StatusCode)
	}

	post, err := http.NewRequest(http.MethodPost, server.base+"/api/turns/active", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err = server.browser.Do(post)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST active turn: status %d, want 405", resp.StatusCode)
	}

	if turnID == "" {
		t.Fatal("turn id missing")
	}
}
