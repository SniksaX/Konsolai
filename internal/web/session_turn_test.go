package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// startSessionServer wires the real handler to a session service and a
// scripted start function, then exchanges the token for the cookie.
func startSessionServer(t *testing.T, svc session.Service, start web.StartTurn) *approvalServer {
	t.Helper()
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: "/tmp/project", Profile: "p", Version: "test",
		History: "not-saved", Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}},
		StartTurn: start,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, h.URL)
	return &approvalServer{t: t, base: h.URL, browser: browser, srv: srv}
}

// postTurnJSON POSTs one turn body and returns the status and raw body.
func (a *approvalServer) postTurnJSON(body string) (int, []byte) {
	a.t.Helper()
	req, err := http.NewRequest(http.MethodPost, a.base+"/api/turns", bytes.NewReader([]byte(body)))
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.browser.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// createTurn POSTs a turn and returns its turn id and session id.
func (a *approvalServer) createTurn(text, sessionID string) (string, string) {
	a.t.Helper()
	body, err := json.Marshal(map[string]string{"text": text, "session_id": sessionID})
	if err != nil {
		a.t.Fatal(err)
	}
	status, raw := a.postTurnJSON(string(body))
	if status != http.StatusCreated {
		a.t.Fatalf("POST /api/turns: status %d body %s", status, raw)
	}
	var out struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		a.t.Fatalf("POST /api/turns: decode %s: %v", raw, err)
	}
	if out.TurnID == "" || out.SessionID == "" {
		a.t.Fatalf("POST /api/turns: ids missing in %s", raw)
	}
	return out.TurnID, out.SessionID
}

// waitTurnDone waits until the server reports no active turn for the session.
func (a *approvalServer) waitTurnDone(sessionID string) {
	a.t.Helper()
	deadline := time.Now().Add(approvalDeadline)
	for time.Now().Before(deadline) {
		resp, err := a.browser.Get(a.base + "/events?session=" + url.QueryEscape(sessionID))
		if err != nil {
			a.t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusNoContent {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	a.t.Fatalf("turn for session %s never became idle", sessionID)
}

// turnStartedSession reads the session named by the first frame of a turn
// stream.
func turnStartedSession(t *testing.T, stream *approvalStream) string {
	t.Helper()
	first, ok := stream.next()
	if !ok {
		t.Fatal("stream ended before turn_started")
	}
	if first.Type != "turn_started" {
		t.Fatalf("first frame %q, want turn_started", first.Type)
	}
	var envelope struct {
		Data struct {
			Session string `json:"session"`
		} `json:"data"`
	}
	if err := json.Unmarshal(first.Data, &envelope); err != nil {
		t.Fatalf("turn_started payload %s: %v", first.Data, err)
	}
	if envelope.Data.Session == "" {
		t.Fatalf("turn_started payload %s carries no session", first.Data)
	}
	return envelope.Data.Session
}

// TestTurnSessionIDs checks the POST /api/turns session contract: an absent
// session_id starts a new session (never the older one by cwd), an existing id
// continues that session, and an unknown id is a contract 404.
func TestTurnSessionIDs(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	ctx := context.Background()
	oldID, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/tmp/project", Title: "old"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.EndSession(ctx, oldID, "finished"); err != nil {
		t.Fatal(err)
	}
	seen := make(chan web.TurnRequest, 4)
	start := func(_ context.Context, req web.TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
		seen <- req
		sink.Emit(event.TurnStarted{})
		return turn.Result{ExitCode: 0}
	}
	server := startSessionServer(t, svc, start)

	// Absent session_id creates a new session, never the older one.
	_, session1 := server.createTurn("first", "")
	if session1 == oldID {
		t.Fatalf("absent session_id resumed the older session %s", oldID)
	}
	if _, err := svc.SessionByID(ctx, session1); err != nil {
		t.Fatalf("created session %s: %v", session1, err)
	}
	if req := <-seen; req.SessionID != session1 {
		t.Fatalf("StartTurn session %q, want %q", req.SessionID, session1)
	}
	stream := server.openEvents()
	if got := turnStartedSession(t, stream); got != session1 {
		t.Fatalf("turn_started session %q, want %q", got, session1)
	}
	stream.collectUntilClosed()
	stream.close()
	server.waitTurnDone(session1)

	// An existing id continues that session.
	_, session2 := server.createTurn("second", session1)
	if session2 != session1 {
		t.Fatalf("continued session %q, want %q", session2, session1)
	}
	if req := <-seen; req.SessionID != session1 {
		t.Fatalf("continued StartTurn session %q, want %q", req.SessionID, session1)
	}
	stream = server.openEvents()
	if got := turnStartedSession(t, stream); got != session1 {
		t.Fatalf("continued turn_started session %q, want %q", got, session1)
	}
	stream.collectUntilClosed()
	stream.close()
	server.waitTurnDone(session1)

	// An unknown id is a contract 404 and starts nothing.
	status, raw := server.postTurnJSON(`{"text":"third","session_id":"00000000-0000-0000-0000-000000000000"}`)
	if status != http.StatusNotFound {
		t.Fatalf("unknown session: status %d body %s", status, raw)
	}
	var apiErr struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &apiErr); err != nil {
		t.Fatalf("unknown session body %s: %v", raw, err)
	}
	if apiErr.Error.Code != "not_found" {
		t.Fatalf("unknown session error %+v", apiErr.Error)
	}
	select {
	case req := <-seen:
		t.Fatalf("unknown session started a turn: %+v", req)
	default:
	}
}

// TestSessionEventStreamOnlyForActiveTurn checks that GET /events?session=X
// answers 204 unless the active turn belongs to X.
func TestSessionEventStreamOnlyForActiveTurn(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	start := func(_ context.Context, _ web.TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
		sink.Emit(event.TurnStarted{})
		started <- struct{}{}
		<-release
		return turn.Result{ExitCode: 0}
	}
	server := startSessionServer(t, svc, start)
	_, sessionID := server.createTurn("blocked", "")
	select {
	case <-started:
	case <-time.After(approvalDeadline):
		t.Fatal("turn did not start")
	}

	// Any other session id gets 204 while the turn is active.
	for _, other := range []string{"00000000-0000-0000-0000-000000000000", sessionID + "-other"} {
		resp, err := server.browser.Get(server.base + "/events?session=" + url.QueryEscape(other))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("other session stream: status %d", resp.StatusCode)
		}
	}

	// The active session gets the live stream and its turn_started names it.
	stream := server.openEventsForSession(sessionID)
	if got := turnStartedSession(t, stream); got != sessionID {
		t.Fatalf("turn_started session %q, want %q", got, sessionID)
	}
	close(release)
	stream.collectUntilClosed()
	stream.close()
	server.waitTurnDone(sessionID)

	// A finished turn is never replayed on a session stream.
	resp, err := server.browser.Get(server.base + "/events?session=" + url.QueryEscape(sessionID))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("finished session stream: status %d", resp.StatusCode)
	}
}

// TestTurnContinuesRecordedSession runs answer turns through the shared
// runner: a turn with an id continues and records into that session, and a
// turn without one opens a new session.
func TestTurnContinuesRecordedSession(t *testing.T) {
	projectDir := t.TempDir()
	t.Chdir(projectDir)
	const answerDecision = `{"intent":"answer","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`
	client, _, endpoint := testsupport.NewProvider(t, answerDecision,
		testsupport.ContentMessage("one"),
		testsupport.ContentMessage("two"),
		testsupport.ContentMessage("three"),
	)
	profile := approvalProfile(endpoint)
	svc := session.NewMemory(session.MemoryOptions{})
	runtime := corestate.New(corestate.Options{})
	startTurn := app.WebStarter(app.WebStarterOptions{
		Profile: profile, Client: client, Mem: memory.NewGuardService(svc, nil),
		Runtime: runtime, Version: "test", CWD: projectDir,
	})
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: projectDir, Profile: profile.Name, Version: "test", History: "saved",
		Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}}, StartTurn: startTurn,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	t.Cleanup(srv.Shutdown)
	server := &approvalServer{t: t, base: h.URL, browser: approvalExchange(t, srv, h.URL), srv: srv}
	ctx := context.Background()

	_, session1 := server.createTurn("one", "")
	stream := server.openEvents()
	if got := turnStartedSession(t, stream); got != session1 {
		t.Fatalf("turn 1 turn_started session %q, want %q", got, session1)
	}
	stream.collectUntilClosed()
	stream.close()
	server.waitTurnDone(session1)
	msgs1, err := svc.LoadMessages(ctx, session1)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs1) != 2 {
		t.Fatalf("turn 1 recorded %d messages, want 2", len(msgs1))
	}

	_, session2 := server.createTurn("two", session1)
	if session2 != session1 {
		t.Fatalf("continued session %q, want %q", session2, session1)
	}
	stream = server.openEvents()
	if got := turnStartedSession(t, stream); got != session1 {
		t.Fatalf("turn 2 turn_started session %q, want %q", got, session1)
	}
	stream.collectUntilClosed()
	stream.close()
	server.waitTurnDone(session1)
	msgs2, err := svc.LoadMessages(ctx, session1)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs2) != 4 {
		t.Fatalf("continued session recorded %d messages, want 4", len(msgs2))
	}

	_, session3 := server.createTurn("three", "")
	if session3 == session1 {
		t.Fatalf("absent session_id reused %q", session1)
	}
	stream = server.openEvents()
	if got := turnStartedSession(t, stream); got != session3 {
		t.Fatalf("turn 3 turn_started session %q, want %q", got, session3)
	}
	stream.collectUntilClosed()
	stream.close()
	server.waitTurnDone(session3)
	if _, err := svc.SessionByID(ctx, session3); err != nil {
		t.Fatalf("new session %s: %v", session3, err)
	}
}
