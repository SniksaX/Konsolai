package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// activeListJSON is the v0.8 GET /api/turns/active body.
type activeListJSON struct {
	Turns []activeTurnEntry `json:"turns"`
}

// activeTurnEntry is one entry of the concurrency discovery contract.
type activeTurnEntry struct {
	TurnID          string          `json:"turn_id"`
	SessionID       string          `json:"session_id"`
	Workspace       string          `json:"workspace"`
	Status          string          `json:"status"`
	StartedAt       string          `json:"started_at"`
	Intent          string          `json:"intent"`
	Model           string          `json:"model"`
	PendingQuestion json.RawMessage `json:"pending_question"`
	LastEventID     uint64          `json:"last_event_id"`
	ModelState      struct {
		Phase     string `json:"phase"`
		ElapsedMS int64  `json:"elapsed_ms"`
		Tokens    int    `json:"tokens"`
	} `json:"model_state"`
	RunningTools []struct {
		ID               string `json:"id"`
		Tool             string `json:"tool"`
		Summary          string `json:"summary"`
		StartedAt        string `json:"started_at"`
		ElapsedMS        int64  `json:"elapsed_ms"`
		WaitingForAnswer bool   `json:"waiting_for_answer"`
		Output           string `json:"output"`
		Truncated        bool   `json:"truncated"`
	} `json:"running_tools"`
}

// getActiveTurns reads GET /api/turns/active; idle is the empty list.
func getActiveTurns(t *testing.T, server *approvalServer) []activeTurnEntry {
	t.Helper()
	status, raw := server.getRaw("/api/turns/active")
	if status != http.StatusOK {
		t.Fatalf("GET /api/turns/active: status %d body %s, want 200", status, raw)
	}
	var out activeListJSON
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode active turns: %v (body %s)", err, raw)
	}
	if out.Turns == nil {
		t.Fatalf("active turns body %s has no turns array", raw)
	}
	return out.Turns
}

// findActive returns the entry for one turn id, or nil.
// jsonNull reports a JSON null payload (a decoded json.RawMessage keeps the
// four bytes "null").
func jsonNull(raw json.RawMessage) bool {
	return len(raw) == 0 || string(raw) == "null"
}

func findActive(turns []activeTurnEntry, turnID string) *activeTurnEntry {
	for i := range turns {
		if turns[i].TurnID == turnID {
			return &turns[i]
		}
	}
	return nil
}

// postTurnBody POSTs one raw turn body and returns the status, body and the
// created ids when it is a 201.
func postTurnBody(t *testing.T, server *approvalServer, body map[string]any) (int, []byte, string, string) {
	t.Helper()
	rawBody, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, server.base+"/api/turns", bytes.NewReader(rawBody))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	if resp.StatusCode == http.StatusCreated {
		if err := json.Unmarshal(raw, &out); err != nil || out.TurnID == "" || out.SessionID == "" {
			t.Fatalf("POST /api/turns: decode %s: %v", raw, err)
		}
	}
	return resp.StatusCode, raw, out.TurnID, out.SessionID
}

// blockerStart is a turn starter a test holds open, one channel pair per
// session, so two sessions can be active at the same time.
type blockerStart struct {
	mu      sync.Mutex
	started map[string]chan struct{}
	release map[string]chan struct{}
}

func newBlockerStart() *blockerStart {
	return &blockerStart{started: map[string]chan struct{}{}, release: map[string]chan struct{}{}}
}

func (b *blockerStart) channel(m map[string]chan struct{}, session string) chan struct{} {
	ch, ok := m[session]
	if !ok {
		ch = make(chan struct{})
		m[session] = ch
	}
	return ch
}

func (b *blockerStart) start() web.StartTurn {
	return func(ctx context.Context, req web.TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
		b.mu.Lock()
		started := b.channel(b.started, req.SessionID)
		release := b.channel(b.release, req.SessionID)
		b.mu.Unlock()
		sink.Emit(event.TurnStarted{})
		sink.Emit(event.TextDelta{Text: "working"})
		close(started)
		select {
		case <-release:
			return turn.Result{}
		case <-ctx.Done():
			return turn.Result{ExitCode: 130}
		}
	}
}

// waitStarted blocks until the turn of one session has begun, with a deadline.
func (b *blockerStart) waitStarted(t *testing.T, sessionID string) {
	t.Helper()
	b.mu.Lock()
	ch := b.channel(b.started, sessionID)
	b.mu.Unlock()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("the turn of session %s never started", sessionID)
	}
}

// releaseTurn lets the turn of one session finish.
func (b *blockerStart) releaseTurn(sessionID string) {
	b.mu.Lock()
	ch := b.channel(b.release, sessionID)
	b.mu.Unlock()
	close(ch)
}

// startBlockerServer builds a real web server whose turns block per session.
func startBlockerServer(t *testing.T, tune func(*web.Options)) (*approvalServer, *blockerStart) {
	t.Helper()
	blocker := newBlockerStart()
	server := startApprovalSiteTuned(t, "ask", approvalActDecision, nil, tune,
		func(_ config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, _ string) web.StartTurn {
			return blocker.start()
		})
	return server, blocker
}

// TestWebRunsTurnsConcurrently proves two sessions run turns at the same time:
// the second turn is accepted while the first is active, both are reported by
// the discovery route, and both end normally.
func TestWebRunsTurnsConcurrently(t *testing.T) {
	server, blocker := startBlockerServer(t, nil)

	status, raw, turnA, sessionA := postTurnBody(t, server, map[string]any{"text": "turn a", "intent": "build"})
	if status != http.StatusCreated {
		t.Fatalf("first turn: status %d body %s", status, raw)
	}
	blocker.waitStarted(t, sessionA)
	streamA := server.openEventsForTurn(turnA)
	defer streamA.close()

	status, raw, turnB, sessionB := postTurnBody(t, server, map[string]any{"text": "turn b", "intent": "build"})
	if status != http.StatusCreated {
		t.Fatalf("second turn in another session: status %d body %s, want 201", status, raw)
	}
	blocker.waitStarted(t, sessionB)
	streamB := server.openEventsForTurn(turnB)
	defer streamB.close()

	if sessionA == sessionB {
		t.Fatalf("both turns used session %q", sessionA)
	}
	turns := getActiveTurns(t, server)
	if len(turns) != 2 {
		t.Fatalf("%d active turns, want 2: %+v", len(turns), turns)
	}
	blocker.releaseTurn(sessionA)
	blocker.releaseTurn(sessionB)
	assertTurnEnd(t, streamA.collectUntilClosed(), 0, "finished")
	assertTurnEnd(t, streamB.collectUntilClosed(), 0, "finished")
	if turns := getActiveTurns(t, server); len(turns) != 0 {
		t.Fatalf("active turns after both finished: %+v", turns)
	}
}

// TestSameSessionSecondTurnIs409 keeps the one-turn-per-session rule and its
// documented message.
func TestSameSessionSecondTurnIs409(t *testing.T) {
	server, blocker := startBlockerServer(t, nil)
	status, raw, turnID, sessionID := postTurnBody(t, server, map[string]any{"text": "first"})
	if status != http.StatusCreated {
		t.Fatalf("first turn: status %d body %s", status, raw)
	}
	blocker.waitStarted(t, sessionID)
	stream := server.openEventsForTurn(turnID)
	defer stream.close()

	status, raw, _, _ = postTurnBody(t, server, map[string]any{"text": "second", "session_id": sessionID})
	if status != http.StatusConflict {
		t.Fatalf("same-session second turn: status %d body %s, want 409", status, raw)
	}
	var apiErr struct {
		Error struct{ Code, Message string }
	}
	if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Code != "busy" ||
		apiErr.Error.Message != "a turn is running in this session; stop it first" {
		t.Fatalf("same-session 409 body %s", raw)
	}
	blocker.releaseTurn(sessionID)
	assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")
}

// TestAboveCapIs429 covers the process cap: above it a turn for another session
// answers 429 with Retry-After, and is accepted once a slot is free.
func TestAboveCapIs429(t *testing.T) {
	server, blocker := startBlockerServer(t, func(opts *web.Options) { opts.MaxTurns = 1 })
	status, raw, turnA, sessionA := postTurnBody(t, server, map[string]any{"text": "first"})
	if status != http.StatusCreated {
		t.Fatalf("first turn: status %d body %s", status, raw)
	}
	blocker.waitStarted(t, sessionA)
	stream := server.openEventsForTurn(turnA)
	defer stream.close()

	req, err := http.NewRequest(http.MethodPost, server.base+"/api/turns", strings.NewReader(`{"text":"second"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("above-cap turn: status %d body %s, want 429", resp.StatusCode, raw)
	}
	if got := resp.Header.Get("Retry-After"); got != "1" {
		t.Fatalf("Retry-After %q, want 1", got)
	}
	var apiErr struct {
		Error struct{ Code, Message string }
	}
	if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Code != "busy" ||
		apiErr.Error.Message != "too many turns are running in this process (max 1); stop one first" {
		t.Fatalf("above-cap body %s", raw)
	}
	blocker.releaseTurn(sessionA)
	assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")

	status, raw, _, _ = postTurnBody(t, server, map[string]any{"text": "second"})
	if status != http.StatusCreated {
		t.Fatalf("turn after a slot freed: status %d body %s, want 201", status, raw)
	}
}

// TestDefaultCapIsFourTurns pins the documented default cap: four turns run at
// once and the fifth different session answers 429 naming max 4.
func TestDefaultCapIsFourTurns(t *testing.T) {
	server, blocker := startBlockerServer(t, nil)
	sessions := make([]string, 0, web.DefaultMaxTurns)
	for i := 0; i < web.DefaultMaxTurns; i++ {
		status, raw, _, sessionID := postTurnBody(t, server, map[string]any{"text": "turn"})
		if status != http.StatusCreated {
			t.Fatalf("turn %d: status %d body %s", i, status, raw)
		}
		blocker.waitStarted(t, sessionID)
		sessions = append(sessions, sessionID)
	}
	status, raw, _, _ := postTurnBody(t, server, map[string]any{"text": "overflow"})
	if status != http.StatusTooManyRequests || !strings.Contains(string(raw),
		"too many turns are running in this process (max 4); stop one first") {
		t.Fatalf("fifth turn: status %d body %s, want 429 naming max 4", status, raw)
	}
	for _, sessionID := range sessions {
		blocker.releaseTurn(sessionID)
	}
}

// TestActiveTurnsListShapes pins the discovery JSON: idle is 200 with an empty
// list; every entry carries workspace, model_state and running_tools.
func TestActiveTurnsListShapes(t *testing.T) {
	server, blocker := startBlockerServer(t, nil)
	idle := getActiveTurns(t, server)
	if len(idle) != 0 {
		t.Fatalf("idle turns %+v, want empty", idle)
	}
	status, raw := server.getRaw("/api/bootstrap")
	if status != http.StatusOK || !strings.Contains(string(raw), `"active_turns":[]`) {
		t.Fatalf("idle bootstrap: status %d body %s, want active_turns:[]", status, raw)
	}

	_, _, turnA, sessionA := postTurnBody(t, server, map[string]any{"text": "turn a", "intent": "build"})
	blocker.waitStarted(t, sessionA)
	_, _, turnB, sessionB := postTurnBody(t, server, map[string]any{"text": "turn b", "intent": "lookup"})
	blocker.waitStarted(t, sessionB)

	turns := getActiveTurns(t, server)
	if len(turns) != 2 {
		t.Fatalf("%d active turns, want 2", len(turns))
	}
	for _, tc := range []struct{ id, session, intent string }{
		{turnA, sessionA, "build"},
		{turnB, sessionB, "lookup"},
	} {
		entry := findActive(turns, tc.id)
		if entry == nil {
			t.Fatalf("turn %s missing from %+v", tc.id, turns)
		}
		if entry.SessionID != tc.session || entry.Workspace != server.projectDir {
			t.Fatalf("turn %s session/workspace %q/%q, want %q/%q", tc.id, entry.SessionID, entry.Workspace, tc.session, server.projectDir)
		}
		if entry.Status != "running" || entry.Model != "test" || entry.Intent != tc.intent {
			t.Fatalf("turn %s status/model/intent %q/%q/%q", tc.id, entry.Status, entry.Model, entry.Intent)
		}
		if _, err := time.Parse(time.RFC3339, entry.StartedAt); err != nil {
			t.Fatalf("turn %s started_at %q: %v", tc.id, entry.StartedAt, err)
		}
		if !jsonNull(entry.PendingQuestion) {
			t.Fatalf("turn %s pending_question = %s, want null", tc.id, entry.PendingQuestion)
		}
		if entry.LastEventID < 1 {
			t.Fatalf("turn %s last_event_id %d, want >= 1", tc.id, entry.LastEventID)
		}
		if entry.ModelState.Phase != "waiting_first_token" || entry.ModelState.Tokens != 0 || entry.ModelState.ElapsedMS < 0 {
			t.Fatalf("turn %s model_state %+v", tc.id, entry.ModelState)
		}
		if entry.RunningTools == nil || len(entry.RunningTools) != 0 {
			t.Fatalf("turn %s running_tools %+v, want []", tc.id, entry.RunningTools)
		}
	}
	status, raw = server.getRaw("/api/bootstrap")
	if status != http.StatusOK || !strings.Contains(string(raw), `"active_turns":[`) {
		t.Fatalf("running bootstrap: status %d body %s", status, raw)
	}
	if bootstrap := bootstrapActiveTurns(t, server.bootstrapBody()); len(bootstrap) != 2 {
		t.Fatalf("bootstrap active_turns %v, want 2", bootstrap)
	}
	detail := server.sessionDetail(sessionA)
	if detail["active_turn"] == nil {
		t.Fatalf("session detail has no active_turn: %v", detail)
	}
	blocker.releaseTurn(sessionA)
	blocker.releaseTurn(sessionB)
}

// TestTurnCancellationIsPerTurn proves cancel targets one turn: the other keeps
// running, the active list stays correct, and the all-turns cancel is
// idempotent.
func TestTurnCancellationIsPerTurn(t *testing.T) {
	server, blocker := startBlockerServer(t, nil)
	_, _, turnA, sessionA := postTurnBody(t, server, map[string]any{"text": "turn a"})
	blocker.waitStarted(t, sessionA)
	streamA := server.openEventsForTurn(turnA)
	defer streamA.close()
	_, _, turnB, sessionB := postTurnBody(t, server, map[string]any{"text": "turn b"})
	blocker.waitStarted(t, sessionB)
	streamB := server.openEventsForTurn(turnB)
	defer streamB.close()

	if status := postEmpty(t, server, "/api/turns/"+turnA+"/cancel"); status != http.StatusNoContent {
		t.Fatalf("cancel turn A: status %d", status)
	}
	assertSingleAbort(t, streamA.collectUntilClosed())
	turns := getActiveTurns(t, server)
	if len(turns) != 1 || turns[0].TurnID != turnB {
		t.Fatalf("active turns after cancelling A: %+v, want only %s", turns, turnB)
	}
	if status := postEmpty(t, server, "/api/turns/"+turnA+"/cancel"); status != http.StatusNotFound {
		t.Fatalf("cancel a finished turn: status %d, want 404", status)
	}
	if status := postEmpty(t, server, "/api/turns/active/cancel"); status != http.StatusNoContent {
		t.Fatalf("cancel all: status %d", status)
	}
	assertSingleAbort(t, streamB.collectUntilClosed())
	if turns := getActiveTurns(t, server); len(turns) != 0 {
		t.Fatalf("active turns after cancel all: %+v", turns)
	}
	if status := postEmpty(t, server, "/api/turns/active/cancel"); status != http.StatusNoContent {
		t.Fatalf("idle cancel all: status %d, want 204", status)
	}
}

// gateProvider is a scripted OpenAI-compatible provider whose content reply can
// be held: it signals when a content request arrived and streams only after the
// test releases the shared gate. It records every request body so a test can
// prove sessions never see each other's conversation.
type gateProvider struct {
	mu       sync.Mutex
	decision string
	replies  []llm.Message
	seen     int
	bodies   []string
	arrived  chan struct{}
	release  chan struct{}
	server   *httptest.Server
	endpoint string
}

func newGateProvider(t *testing.T, decision string, replies ...llm.Message) (*llm.Client, *gateProvider) {
	t.Helper()
	p := &gateProvider{decision: decision, replies: replies, arrived: make(chan struct{}, 8), release: make(chan struct{})}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "test", "max_model_len": 16384}}})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "Classify the user's request") {
			p.mu.Lock()
			decision := p.decision
			p.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": decision}}},
				"usage":   map[string]int{"prompt_tokens": 5, "completion_tokens": 2},
			})
			return
		}
		p.mu.Lock()
		p.bodies = append(p.bodies, string(body))
		idx := p.seen
		p.seen++
		var msg llm.Message
		if idx < len(p.replies) {
			msg = p.replies[idx]
		}
		p.mu.Unlock()
		select {
		case p.arrived <- struct{}{}:
		default:
		}
		select {
		case <-p.release:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		payload, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"delta": map[string]any{"content": msg.Content}}}})
		_, _ = io.WriteString(w, "data: "+string(payload)+"\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	})
	p.server = httptest.NewServer(mux)
	t.Cleanup(p.server.Close)
	p.endpoint = p.server.URL + "/v1"
	return llm.New(p.endpoint, "test"), p
}

// waitArrivals blocks until n content calls arrived, with a deadline.
func (p *gateProvider) waitArrivals(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		select {
		case <-p.arrived:
		case <-time.After(5 * time.Second):
			t.Fatalf("%d of %d content calls arrived", i, n)
		}
	}
}

// bodiesCopy returns the recorded content request bodies.
func (p *gateProvider) bodiesCopy() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.bodies...)
}

// startGateServer builds the real runner chain over a gate provider.
func startGateServer(t *testing.T, decision string, replies ...llm.Message) (*approvalServer, *gateProvider) {
	t.Helper()
	client, provider := newGateProvider(t, decision, replies...)
	server := startApprovalSiteTuned(t, "ask", decision, nil, nil,
		func(profile config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, projectDir string) web.StartTurn {
			return app.WebStarter(app.WebStarterOptions{
				Profile: profile, Client: client, Mem: memory.NewGuard(nil, nil),
				Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: projectDir,
			})
		})
	return server, provider
}

// TestTurnsShareRuntimeWithoutSharingRunnerState proves each concurrent turn
// uses its own runner, sees only its own session conversation, and finishes.
func TestTurnsShareRuntimeWithoutSharingRunnerState(t *testing.T) {
	client, provider := newGateProvider(t, approvalAnswerDecision,
		testsupport.ContentMessage("answer alpha"),
		testsupport.ContentMessage("answer beta"),
	)
	var mu sync.Mutex
	var runners []*turn.Runner
	server := startApprovalSiteTuned(t, "ask", approvalAnswerDecision, nil, nil,
		func(profile config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, projectDir string) web.StartTurn {
			return app.WebStarter(app.WebStarterOptions{
				Profile: profile, Client: client, Mem: memory.NewGuard(nil, nil),
				Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: projectDir,
				TurnRunner: func(runner *turn.Runner) {
					mu.Lock()
					runners = append(runners, runner)
					mu.Unlock()
				},
			})
		})

	_, _, turnA, sessionA := postTurnBody(t, server, map[string]any{"text": "alpha unique prompt"})
	_, _, turnB, sessionB := postTurnBody(t, server, map[string]any{"text": "beta unique prompt"})
	if sessionA == sessionB {
		t.Fatal("the two turns shared a session")
	}
	provider.waitArrivals(t, 2)
	if turns := getActiveTurns(t, server); len(turns) != 2 {
		t.Fatalf("%d active turns, want 2", len(turns))
	}
	mu.Lock()
	got := append([]*turn.Runner(nil), runners...)
	mu.Unlock()
	if len(got) != 2 || got[0] == got[1] {
		t.Fatalf("per-turn runners %v, want two distinct runner states", got)
	}
	for _, runner := range got {
		if runner.Sink == nil || runner.OpenConfirm == nil {
			t.Fatalf("per-turn runner %p is not wired for its own turn", runner)
		}
	}
	close(provider.release)
	streamA := server.openEventsForTurn(turnA)
	defer streamA.close()
	streamB := server.openEventsForTurn(turnB)
	defer streamB.close()
	assertTurnEnd(t, streamA.collectUntilClosed(), 0, "finished")
	assertTurnEnd(t, streamB.collectUntilClosed(), 0, "finished")

	// No conversation marker of one session may appear in the other session's
	// model request.
	bodies := provider.bodiesCopy()
	alphaInBeta, betaInAlpha := false, false
	for _, body := range bodies {
		if strings.Contains(body, "beta unique prompt") && strings.Contains(body, "answer alpha") {
			alphaInBeta = true
		}
		if strings.Contains(body, "alpha unique prompt") && strings.Contains(body, "answer beta") {
			betaInAlpha = true
		}
	}
	if alphaInBeta || betaInAlpha {
		t.Fatalf("session history leaked between concurrent turns: alphaInBeta=%v betaInAlpha=%v", alphaInBeta, betaInAlpha)
	}
}

// TestTurnStreamsStayIsolatedWithConcurrentTurns proves a ?turn= stream carries
// only its own turn while two turns run: the other turn's frames never appear
// and ending one turn does not end the other stream.
func TestTurnStreamsStayIsolatedWithConcurrentTurns(t *testing.T) {
	tagger := newSessionTagStart()
	server := startApprovalSiteTuned(t, "ask", approvalActDecision, nil, nil,
		func(_ config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, _ string) web.StartTurn {
			return tagger.start()
		})
	_, _, turnA, sessionA := postTurnBody(t, server, map[string]any{"text": "a"})
	_, _, turnB, sessionB := postTurnBody(t, server, map[string]any{"text": "b"})
	streamA := server.openEventsForTurn(turnA)
	defer streamA.close()
	streamB := server.openEventsForTurn(turnB)
	defer streamB.close()

	frameA, ok := streamA.next()
	if !ok || !strings.Contains(string(frameA.Data), "session-"+sessionA) {
		t.Fatalf("turn A stream first frame %q %s", frameA.Type, frameA.Data)
	}
	frameB, ok := streamB.next()
	if !ok || !strings.Contains(string(frameB.Data), "session-"+sessionB) {
		t.Fatalf("turn B stream first frame %q %s", frameB.Type, frameB.Data)
	}
	tagger.releaseSession(sessionA)
	assertTurnEnd(t, streamA.collectUntilClosed(), 0, "finished")
	if active := server.activeTurnFor(turnB); active == nil {
		t.Fatal("turn B ended when turn A ended")
	}
	tagger.releaseSession(sessionB)
	assertTurnEnd(t, streamB.collectUntilClosed(), 0, "finished")
}

// TestAnswerTargetsTheOwningTurn proves a question can only be answered through
// the turn that owns it: with two concurrent plan questions, answering B's
// question id through turn A is refused, and each turn settles with its own
// answer.
func TestAnswerTargetsTheOwningTurn(t *testing.T) {
	// The two concurrent turns consume one shared scripted queue in arrival
	// order. Both plan replies come first (each turn asks for its plan before
	// either is answered). After that the turns are answered one at a time, A
	// to its end and then B, so the queue holds A's write and finish, then B's
	// write and finish: no turn can take the other's reply whatever the
	// scheduling between the two answers.
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("write the notes", []string{"notes.md"}, nil),
		approvalPlan("write the notes", []string{"notes.md"}, nil),
		approvalToolCall("w1", "write_file", map[string]any{"path": "notes.md", "content": "hello"}),
		testsupport.FinishCall(),
		approvalToolCall("w2", "write_file", map[string]any{"path": "notes.md", "content": "hello"}),
		testsupport.FinishCall(),
	)
	workspaceA, workspaceB := t.TempDir(), t.TempDir()
	_, _, turnA, sessionA := postTurnBody(t, server, map[string]any{"text": "write", "workspace": workspaceA})
	_, _, turnB, sessionB := postTurnBody(t, server, map[string]any{"text": "write", "workspace": workspaceB})
	streamA := server.openEventsForTurn(turnA)
	defer streamA.close()
	streamB := server.openEventsForTurn(turnB)
	defer streamB.close()
	_, frameA := streamA.collectUntilQuestion()
	questionA := frameA.question(t)
	_, frameB := streamB.collectUntilQuestion()
	questionB := frameB.question(t)
	if questionA.QuestionID == questionB.QuestionID {
		t.Fatalf("both turns share the question id %q", questionA.QuestionID)
	}

	// Answering B's question through turn A is refused and leaves the question
	// pending on B.
	status, raw := server.postAnswer(turnA, `{"question_id":"`+questionB.QuestionID+`","decision":"approve"}`)
	if status != http.StatusBadRequest {
		t.Fatalf("cross-turn answer: status %d body %s, want 400", status, raw)
	}
	// A settles with its own answer while B's question is still pending, then B
	// settles with its own.
	server.answerQuestion(turnA, questionA.QuestionID, "approve")
	assertTurnEnd(t, streamA.collectUntilClosed(), 0, "finished")
	if active := server.activeTurnFor(turnB); active == nil {
		t.Fatal("turn B ended when turn A ended")
	}
	server.answerQuestion(turnB, questionB.QuestionID, "approve")
	assertTurnEnd(t, streamB.collectUntilClosed(), 0, "finished")
	for _, workspace := range []string{workspaceA, workspaceB} {
		if content, err := os.ReadFile(filepath.Join(workspace, "notes.md")); err != nil || string(content) != "hello" {
			t.Fatalf("workspace %s write: %q %v", workspace, content, err)
		}
	}
	if sessionA == sessionB {
		t.Fatalf("both turns used session %q", sessionA)
	}
}
