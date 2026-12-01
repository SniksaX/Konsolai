package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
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
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// turnedEnded is the decoded turn_ended payload.
type turnEndedFrame struct {
	Status   string `json:"status"`
	ExitCode int    `json:"exit_code"`
	Reason   string `json:"reason"`
}

// assertOneEnded requires exactly one turn_ended frame, immediately followed by
// stream_closed, and returns its payload.
func assertOneEnded(t *testing.T, frames []approvalFrame) turnEndedFrame {
	t.Helper()
	count := 0
	var out turnEndedFrame
	for _, f := range frames {
		if f.Type != "turn_ended" {
			continue
		}
		count++
		var env struct {
			Version int             `json:"version"`
			Type    string          `json:"type"`
			Data    json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(f.Data, &env); err != nil {
			t.Fatalf("turn_ended frame is not a versioned envelope: %v (%s)", err, f.Data)
		}
		if env.Version != 1 || env.Type != "turn_ended" {
			t.Fatalf("turn_ended envelope %d/%q", env.Version, env.Type)
		}
		if err := json.Unmarshal(env.Data, &out); err != nil {
			t.Fatalf("decode turn_ended payload: %v (%s)", err, env.Data)
		}
	}
	if count != 1 {
		t.Fatalf("%d turn_ended frames, want exactly 1: %v", count, frameTypes(frames))
	}
	if len(frames) < 2 || frames[len(frames)-2].Type != "turn_ended" || frames[len(frames)-1].Type != "stream_closed" {
		t.Fatalf("stream tail %v, want turn_ended then stream_closed", frameTypes(frames))
	}
	return out
}

// assertSanitizedReason checks a turn_ended reason is a short human phrase with
// no URL, credential, SQL or newline.
func assertSanitizedReason(t *testing.T, reason string) {
	t.Helper()
	if reason == "" {
		t.Fatal("failed/aborted turn has no reason")
	}
	for _, bad := range []string{"://", "postgres", "password", "secret", "SQLSTATE", "\n", "SELECT "} {
		if strings.Contains(strings.ToLower(reason), strings.ToLower(bad)) {
			t.Fatalf("reason %q leaks %q", reason, bad)
		}
	}
	if len([]rune(reason)) > 160 {
		t.Fatalf("reason %q is not short (%d runes)", reason, len([]rune(reason)))
	}
}

// TestTurnEndedReasonProviderError covers a provider that answers HTTP errors:
// one failed turn_ended with exit 1 and a sanitized reason, then a free slot.
func TestTurnEndedReasonProviderError(t *testing.T) {
	server := startApprovalSiteTuned(t, "ask", approvalAnswerDecision, nil, nil,
		func(profile config.Profile, client *llm.Client, _ *testsupport.ScriptedProvider, projectDir string) web.StartTurn {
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
	_, _ = server.postTurnIDs("say hello", "")
	stream := server.openEvents()
	defer stream.close()
	tail := stream.collectUntilClosed()
	ended := assertOneEnded(t, tail)
	if ended.Status != "failed" || ended.ExitCode != 1 {
		t.Fatalf("provider error ended %+v, want failed/1", ended)
	}
	assertSanitizedReason(t, ended.Reason)
	if status, _ := server.getActiveTurn(); status != http.StatusNoContent {
		t.Fatalf("active turn after a provider error: status %d, want 204", status)
	}
}

// TestTurnEndedReasonProviderTimeout covers a model call that never answers
// within the client's idle timeout: one failed end with a reason.
func TestTurnEndedReasonProviderTimeout(t *testing.T) {
	server := startApprovalSiteTuned(t, "ask", approvalAnswerDecision, nil, nil,
		func(profile config.Profile, client *llm.Client, _ *testsupport.ScriptedProvider, projectDir string) web.StartTurn {
			client.SetIdleTimeout(50 * time.Millisecond)
			client.SetRetry(0, time.Millisecond)
			return app.WebStarter(app.WebStarterOptions{
				Profile: profile, Client: client, Mem: memory.NewGuard(nil, nil),
				Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: projectDir,
			})
		},
	)
	server.provider.HoldNextReply(make(chan struct{})) // never released
	_, _ = server.postTurnIDs("say hello", "")
	stream := server.openEvents()
	defer stream.close()
	ended := assertOneEnded(t, stream.collectUntilClosed())
	if ended.Status != "failed" || ended.ExitCode != 1 {
		t.Fatalf("provider timeout ended %+v, want failed/1", ended)
	}
	assertSanitizedReason(t, ended.Reason)
	if !strings.Contains(strings.ToLower(ended.Reason), "respond") && !strings.Contains(strings.ToLower(ended.Reason), "model") {
		t.Fatalf("timeout reason %q does not name the model problem", ended.Reason)
	}
	if status, _ := server.getActiveTurn(); status != http.StatusNoContent {
		t.Fatalf("active turn after a provider timeout: status %d, want 204", status)
	}
}

// panicAction is a tool action that panics, standing in for a bug in a tool.
type panicAction struct{}

func (panicAction) Summary() string        { return "panic_tool" }
func (panicAction) Preview() string        { return "panic_tool" }
func (panicAction) Kind() tools.ActionKind { return tools.ReadOnly }
func (panicAction) Run(context.Context) (tools.Result, error) {
	panic("tool exploded on a fake nil map")
}

type panicTool struct{}

func (panicTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Type: "function", Function: llm.FunctionSpec{
		Name: "panic_tool", Description: "panics", Parameters: jsonRaw(`{"type":"object","properties":{}}`),
	}}
}

func (panicTool) Prepare(string) (tools.Action, error) { return panicAction{}, nil }

// TestTurnPanicEndsFailedAndFreesTheSlot proves the turn goroutine recovers a
// tool panic: the process survives, the stream still ends with one failed
// turn_ended (reason "internal error") plus stream_closed, and the active slot
// is freed. The stack goes to the injected log writer.
func TestTurnPanicEndsFailedAndFreesTheSlot(t *testing.T) {
	var logs bytes.Buffer
	var logsMu sync.Mutex
	server := startApprovalSiteTuned(t, "ask", approvalActDecision, nil,
		func(o *web.Options) {
			o.LogWriter = writerFunc(func(p []byte) (int, error) {
				logsMu.Lock()
				defer logsMu.Unlock()
				return logs.Write(p)
			})
		},
		func(profile config.Profile, client *llm.Client, _ *testsupport.ScriptedProvider, projectDir string) web.StartTurn {
			guard, err := safety.NewAt(projectDir, projectDir)
			if err != nil {
				t.Fatal(err)
			}
			registry := tools.NewRegistry(guard, io.Discard, nil, nil, nil).Add(panicTool{})
			return app.WebStarter(app.WebStarterOptions{
				Profile: profile, Client: client, Mem: memory.NewGuard(nil, nil),
				Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: projectDir,
				Tools: registry,
			})
		},
		approvalPlan("panic", []string{"a.txt"}, nil),
		approvalToolCall("t1", "panic_tool", map[string]any{}),
		testsupport.FinishCall(),
	)
	turnID, _ := server.postTurnIDs("trigger the panic", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	_, frame := stream.collectUntilQuestion()
	question := frame.question(t)
	server.answerQuestion(turnID, question.QuestionID, "approve")

	ended := assertOneEnded(t, stream.collectUntilClosed())
	if ended.Status != "failed" || ended.ExitCode != 1 {
		t.Fatalf("panicked turn ended %+v, want failed/1", ended)
	}
	if ended.Reason != "internal error" {
		t.Fatalf("panicked turn reason %q, want %q", ended.Reason, "internal error")
	}
	if status, _ := server.getActiveTurn(); status != http.StatusNoContent {
		t.Fatalf("active turn after a panic: status %d, want 204", status)
	}
	logsMu.Lock()
	logged := logs.String()
	logsMu.Unlock()
	if !strings.Contains(logged, "panic") || !strings.Contains(logged, "panic_tool") && !strings.Contains(logged, "goroutine") {
		t.Fatalf("panic stack was not logged: %q", logged)
	}
	// No second non-terminal stream is left behind.
	if status := server.getBounded("/events?turn=" + turnID); status != http.StatusOK {
		t.Fatalf("replay of the panicked turn: status %d, want 200", status)
	}
}

// writerFunc adapts a function to io.Writer.
type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// failFirstCreate is a session service whose first CreateSession fails with a
// database error carrying a fake connection string.
type failFirstCreate struct {
	session.Service
	mu       sync.Mutex
	failures int
}

func (f *failFirstCreate) CreateSession(ctx context.Context, ns store.NewSession) (string, error) {
	f.mu.Lock()
	if f.failures > 0 {
		f.failures--
		f.mu.Unlock()
		return "", errors.New("postgres://postgres:" + "sec" + "ret@localhost:55433/konsolai_test: SQLSTATE 08006 connection refused")
	}
	f.mu.Unlock()
	return f.Service.CreateSession(ctx, ns)
}

// TestSessionStoreErrorIsReported covers a session-store failure on the turn
// start path: the POST answers a redacted 500, no active slot is left behind,
// and a retried turn works once the store recovers.
func TestSessionStoreErrorIsReported(t *testing.T) {
	projectDir := t.TempDir()
	t.Chdir(projectDir)
	client, provider, endpoint := testsupport.NewProvider(t, approvalAnswerDecision,
		testsupport.ContentMessage("recovered answer"))
	service := &failFirstCreate{Service: session.NewMemory(session.MemoryOptions{}), failures: 1}
	profile := approvalProfile(endpoint)
	startTurn := app.WebStarter(app.WebStarterOptions{
		Profile: profile, Client: client, Mem: memory.NewGuard(nil, nil),
		Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: projectDir,
	})
	srv, err := web.New(web.Options{
		Sessions: service, CWD: projectDir, Profile: profile.Name, Version: "test",
		Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}}, StartTurn: startTurn,
	})
	if err != nil {
		t.Fatal(err)
	}
	raw := httptest.NewServer(srv.Handler())
	t.Cleanup(raw.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, raw.URL)
	server := &approvalServer{t: t, base: raw.URL, browser: browser, projectDir: projectDir, srv: srv, provider: provider, sessions: service}

	status, body := server.postTurnRaw("hello", "")
	if status != http.StatusInternalServerError {
		t.Fatalf("failed session create: status %d body %s, want 500", status, body)
	}
	for _, leak := range []string{"://", "postgres:", "secret", "SQLSTATE"} {
		if strings.Contains(string(body), leak) {
			t.Fatalf("session error body leaks %q: %s", leak, body)
		}
	}
	if status, _ := server.getActiveTurn(); status != http.StatusNoContent {
		t.Fatalf("active turn after a store error: status %d, want 204", status)
	}
	// The store recovered: the same browser can start a turn and finish it.
	turnID, _ := server.postTurnIDs("hello", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	tail := stream.collectUntilClosed()
	ended := assertOneEnded(t, tail)
	if ended.Status != "finished" || ended.ExitCode != 0 {
		t.Fatalf("turn after a recovered store ended %+v, want finished/0", ended)
	}
	if ended.Reason != "" {
		t.Fatalf("finished turn carries reason %q, want none", ended.Reason)
	}
}

// TestTurnEndedRemoteRefusal covers the page declining the remote-model
// question: the refusal ends the turn with a status and a sanitized reason.
func TestTurnEndedRemoteRefusal(t *testing.T) {
	server := startRemoteApprovalServer(t, true)
	turnID := server.postTurn("hello", "")
	stream := server.openEvents()
	defer stream.close()
	question, _ := nextQuestion(t, stream, "remote_confirm")
	server.answerQuestion(turnID, question.QuestionID, "no")
	ended := assertOneEnded(t, stream.collectUntilClosed())
	if ended.Status == "finished" {
		t.Fatalf("declined remote turn ended %+v", ended)
	}
	if ended.Reason == "" {
		t.Fatalf("declined remote turn has no reason (%+v)", ended)
	}
	assertSanitizedReason(t, ended.Reason)
	if status, _ := server.getActiveTurn(); status != http.StatusNoContent {
		t.Fatalf("active turn after a remote refusal: status %d, want 204", status)
	}
}

// TestClosedClientTurnKeepsRunning proves a dropped SSE consumer does not
// cancel the turn: it keeps running, stays discoverable, and finishes normally
// for a client that reattaches.
func TestClosedClientTurnKeepsRunning(t *testing.T) {
	server, ctrl := startControlledServer(t)
	turnID, _ := server.postTurnIDs("long work", "")
	stream := server.openEventsForTurn(turnID)
	first, ok := stream.next()
	if !ok || first.Type != "turn_started" {
		t.Fatalf("first frame %q", first.Type)
	}
	stream.close() // the page goes away mid-turn

	if status, active := server.getActiveTurn(); status != http.StatusOK || active.TurnID != turnID {
		t.Fatalf("turn after the consumer left: status %d body %+v, want 200 and the same turn", status, active)
	}
	close(ctrl.release)
	reattached := server.openEventsForTurn(turnID)
	defer reattached.close()
	tail := reattached.collectUntilClosed()
	ended := assertOneEnded(t, tail)
	if ended.Status != "finished" || ended.ExitCode != 0 {
		t.Fatalf("turn after the consumer left ended %+v, want finished/0", ended)
	}
}

// TestTurnWithoutCoreEventsEndsOnce covers a starter that returns an exit code
// without publishing a single event (a pre-turn configuration failure): the
// server still publishes exactly one turn_ended plus stream_closed and frees
// the slot.
func TestTurnWithoutCoreEventsEndsOnce(t *testing.T) {
	server := startApprovalSiteTuned(t, "ask", approvalAnswerDecision, nil, nil,
		func(_ config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, _ string) web.StartTurn {
			return func(context.Context, web.TurnRequest, event.Sink, interaction.Interactor) turn.Result {
				return turn.Result{ExitCode: 1}
			}
		})
	turnID, _ := server.postTurnIDs("hello", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	frames := stream.collectUntilClosed()
	ended := assertOneEnded(t, frames)
	if ended.Status != "failed" || ended.ExitCode != 1 {
		t.Fatalf("event-less turn ended %+v, want failed/1", ended)
	}
	assertSanitizedReason(t, ended.Reason)
	if status, _ := server.getActiveTurn(); status != http.StatusNoContent {
		t.Fatalf("active turn after an event-less failure: status %d, want 204", status)
	}
}

// TestNoStarterKeepsTurnEndpointsClosed covers the unwired adapter: the turn
// endpoint is 501 and there is never an active turn, so a page sees a clear
// not-wired answer instead of a stuck process.
func TestNoStarterKeepsTurnEndpointsClosed(t *testing.T) {
	server := startApprovalSiteTuned(t, "ask", approvalAnswerDecision, nil, nil,
		func(config.Profile, *llm.Client, *testsupport.ScriptedProvider, string) web.StartTurn {
			return nil
		})
	if status, body := server.postTurnRaw("hello", ""); status != http.StatusNotImplemented {
		t.Fatalf("POST turn without a starter: status %d body %s, want 501", status, body)
	}
	if status, _ := server.getActiveTurn(); status != http.StatusNoContent {
		t.Fatalf("active turn without a starter: status %d, want 204", status)
	}
}
