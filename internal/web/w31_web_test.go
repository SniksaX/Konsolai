package web_test

// WEB-31: the specific exit-5 reason (last failing check + exit code) reaches
// turn_ended, the stored last_reason and the trace turn-end line.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/trace"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

func TestW31TurnEndNamesTheFailingCheck(t *testing.T) {
	dir := t.TempDir()
	var buf lockedBuffer
	logger, err := trace.Open(dir, &buf)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		logger.Close()
		trace.Install(nil)
	})
	wantReason := "checks failed: cd . && bun test (exit 1)"
	srv, err := web.New(web.Options{
		Sessions: session.NewMemory(session.MemoryOptions{}), CWD: "/tmp/w31/project", Profile: "w31",
		Version: "test", History: "not-saved", Approval: "ask", Token: "exchange-token",
		StartTurn: func(context.Context, web.TurnRequest, event.Sink, interaction.Interactor) turn.Result {
			return turn.Result{ExitCode: 5, Reason: wantReason}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	browser := approvalExchange(t, srv, h.URL)
	payload, _ := json.Marshal(map[string]string{"text": "run the tests"})
	req, _ := http.NewRequest(http.MethodPost, h.URL+"/api/turns", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", h.URL)
	resp, err := browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var created struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("turn status %d", resp.StatusCode)
	}
	server := &approvalServer{t: t, base: h.URL, browser: browser, srv: srv}
	stream := server.openEventsForTurn(created.TurnID)
	frames := stream.collectUntilClosed()
	var gotReason string
	for _, frame := range frames {
		if frame.Type != "turn_ended" {
			continue
		}
		var end struct {
			Data struct {
				ExitCode int    `json:"exit_code"`
				Reason   string `json:"reason"`
			} `json:"data"`
		}
		_ = json.Unmarshal(frame.Data, &end)
		if end.Data.ExitCode != 5 {
			t.Fatalf("exit %d", end.Data.ExitCode)
		}
		gotReason = end.Data.Reason
	}
	if gotReason != wantReason {
		t.Fatalf("turn_ended reason %q, want %q", gotReason, wantReason)
	}
	// The session list/detail last_reason carries the same text.
	detailResp, err := browser.Get(h.URL + "/api/sessions/" + created.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	var detail struct {
		LastReason string `json:"last_reason"`
	}
	_ = json.NewDecoder(detailResp.Body).Decode(&detail)
	detailResp.Body.Close()
	if detail.LastReason != wantReason {
		t.Fatalf("last_reason %q, want %q", detail.LastReason, wantReason)
	}
	// The trace turn-end line is level error with the reason.
	out := buf.String()
	if !strings.Contains(out, " error turn end ") || !strings.Contains(out, "reason="+wantReason) || !strings.Contains(out, "exit_code=5") {
		t.Fatalf("trace turn end misses the reason:\n%s", out)
	}
}

// TestW31FailingCheckRunTrace is the real production-chain run: a tiny Go
// project with a failing test, the real agent executing `go test ./...` via the
// real shell tool, a repeated rejected mutating call to reach exit 5, and the
// trace capturing the tool exit code and the specific turn-end reason.
func TestW31FailingCheckRunTrace(t *testing.T) {
	dir := t.TempDir()
	var buf lockedBuffer
	logger, err := trace.Open(dir, &buf)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		logger.Close()
		trace.Install(nil)
	})
	server := startPostgresS1Server(t, buildDecision,
		approvalPlan("run the failing test", []string{"fail_test.go"}, []string{"go test ./..."}),
		approvalToolCall("s1", "run_shell", map[string]any{"command": "go test ./..."}),
		approvalToolCall("m1", "run_shell", map[string]any{"command": "echo hi > blocked.txt"}),
		approvalToolCall("m2", "run_shell", map[string]any{"command": "echo hi > blocked.txt"}),
	)
	if err := os.WriteFile(filepath.Join(server.projectDir, "go.mod"), []byte("module w31demo\n\ngo 1.22\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(server.projectDir, "fail_test.go"), []byte("package main\n\nimport \"testing\"\n\nfunc TestFails(t *testing.T) { t.Fatalf(\"expected 2 received 3\") }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	turnID, sessionID := e2eBrowserTurn(t, server.approvalServer, "run the failing test", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	// The plan is approved once; the two identical outside-plan mutating calls
	// are rejected by the page, which is the exit-5 ErrRejected class.
	for _, decision := range []string{"approve", "reject", "reject"} {
		_, question := stream.collectUntilQuestion()
		server.answerQuestion(turnID, question.question(t).QuestionID, decision)
	}
	frames := stream.collectUntilClosed()
	var ended struct {
		ExitCode int    `json:"exit_code"`
		Reason   string `json:"reason"`
	}
	for _, frame := range frames {
		if frame.Type != "turn_ended" {
			continue
		}
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		_ = json.Unmarshal(frame.Data, &envelope)
		_ = json.Unmarshal(envelope.Data, &ended)
	}
	if ended.ExitCode != 5 {
		t.Fatalf("turn exit %d, want 5 (reason %q); trace:\n%s", ended.ExitCode, ended.Reason, buf.String())
	}
	wantReason := "stopped: it went round in circles · last check failed: go test ./... (exit 1)"
	if ended.Reason != wantReason {
		t.Fatalf("turn reason %q, want %q; trace:\n%s", ended.Reason, wantReason, buf.String())
	}
	_, detailRaw := server.getRaw("/api/sessions/" + sessionID)
	if !strings.Contains(string(detailRaw), `"last_reason":"`+wantReason+`"`) {
		t.Fatalf("last_reason missing %q: %s", wantReason, detailRaw)
	}
	out := buf.String()
	if !strings.Contains(out, "error tool finished") || !strings.Contains(out, "name=run_shell") || !strings.Contains(out, "exit_code=1") {
		t.Fatalf("trace misses the failing tool line:\n%s", out)
	}
	if !strings.Contains(out, "error turn end") || !strings.Contains(out, "reason="+wantReason) || !strings.Contains(out, "exit_code=5") {
		t.Fatalf("trace misses the specific turn end:\n%s", out)
	}
	// Restart: a brand-new Server/Service over the same store still returns the
	// persisted last_reason (no in-process cache involved).
	stored, err := server.store.SessionByID(context.Background(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := web.New(web.Options{
		Sessions: session.NewPostgres(server.store), CWD: server.projectDir, Profile: stored.Profile,
		Version: "test", History: "saved", Approval: "ask", Token: "restart-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	restartHTTP := httptest.NewServer(restarted.Handler())
	t.Cleanup(restartHTTP.Close)
	restartBrowser := approvalExchange(t, restarted, restartHTTP.URL)
	restartResp, err := restartBrowser.Get(restartHTTP.URL + "/api/sessions/" + sessionID)
	if err != nil {
		t.Fatal(err)
	}
	var restartDetail struct {
		LastReason string `json:"last_reason"`
	}
	_ = json.NewDecoder(restartResp.Body).Decode(&restartDetail)
	restartResp.Body.Close()
	if restartDetail.LastReason != wantReason {
		t.Fatalf("after restart last_reason %q, want %q", restartDetail.LastReason, wantReason)
	}
	// A later turn that finishes ok clears the stored reason.
	okSrv, err := web.New(web.Options{
		Sessions: session.NewPostgres(server.store), CWD: server.projectDir, Profile: stored.Profile,
		Version: "test", History: "saved", Approval: "ask", Token: "restart-token-2",
		StartTurn: func(context.Context, web.TurnRequest, event.Sink, interaction.Interactor) turn.Result {
			return turn.Result{ExitCode: 0}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	okHTTP := httptest.NewServer(okSrv.Handler())
	t.Cleanup(okHTTP.Close)
	okBrowser := approvalExchange(t, okSrv, okHTTP.URL)
	body, _ := json.Marshal(map[string]string{"text": "try again", "session_id": sessionID})
	req, _ := http.NewRequest(http.MethodPost, okHTTP.URL+"/api/turns", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", okHTTP.URL)
	resp, err := okBrowser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var okTurn struct {
		TurnID string `json:"turn_id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&okTurn)
	resp.Body.Close()
	okServer := &approvalServer{t: t, base: okHTTP.URL, browser: okBrowser, srv: okSrv}
	okStream := okServer.openEventsForTurn(okTurn.TurnID)
	okStream.collectUntilClosed()
	okStream.close()
	clearedResp, err := okBrowser.Get(okHTTP.URL + "/api/sessions/" + sessionID)
	if err != nil {
		t.Fatal(err)
	}
	var cleared struct {
		LastReason string `json:"last_reason"`
	}
	_ = json.NewDecoder(clearedResp.Body).Decode(&cleared)
	clearedResp.Body.Close()
	if cleared.LastReason != "" {
		t.Fatalf("last_reason not cleared after a successful turn: %q", cleared.LastReason)
	}
}
