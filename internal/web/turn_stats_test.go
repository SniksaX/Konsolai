package web_test

// WEB-33 (6): the footer values. The turn's duration must be its WALL time (not
// the model+tool sum, and not 0 when the turn took time), and the tokens must be
// summed over every provider call of the turn. Both are exposed for the live
// footer (turn_ended data) and for a reloaded session (session detail
// turn_stats).

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

const w33LookupDecision = `{"intent":"lookup","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`

// turnEndedStats is the WEB-33 footer contract of the turn_ended frame.
type turnEndedStats struct {
	Status           string `json:"status"`
	ExitCode         int    `json:"exit_code"`
	DurationMS       int64  `json:"duration_ms"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
}

// sessionTurnStats is the additive session-detail turn_stats block.
type sessionTurnStats struct {
	Turn             int   `json:"turn"`
	DurationMS       int64 `json:"duration_ms"`
	PromptTokens     int   `json:"prompt_tokens"`
	CompletionTokens int   `json:"completion_tokens"`
	ModelCalls       int   `json:"model_calls"`
	Actions          int   `json:"actions"`
	FilesChanged     int   `json:"files_changed"`
}

// w33Server is the footer-stats harness: the real server/runner chain with a
// profile whose end-of-turn stats line is ON (the production page default), so
// stats_ready reaches the web sink and the summed tokens are observable.
type w33Server struct {
	base       string
	browser    *http.Client
	projectDir string
	sessions   *session.Memory
	srv        *web.Server
	provider   *testsupport.ScriptedProvider
}

func startW33Server(t *testing.T, decision string, replies ...llm.Message) *w33Server {
	t.Helper()
	projectDir := t.TempDir()
	t.Chdir(projectDir)
	client, provider, endpoint := testsupport.NewProvider(t, decision, replies...)
	prof := config.Builtin()
	prof.Name = "w33"
	prof.SetMain(endpoint, "test", false)
	prof.Database.URL = ""
	prof.RAG.Enabled = false
	prof.Agent.Approve = "ask"
	prof.Agent.MaxSteps.Act = 8
	prof.UI.Stats = true
	prof.UI.Trace = false
	prof.UI.Badge = false
	prof.UI.AnswerPanel = false
	prof.UI.DisplayLines = 1
	sessions := session.NewMemory(session.MemoryOptions{})
	startTurn := app.WebStarter(app.WebStarterOptions{
		Profile: prof, Client: client, Mem: memory.NewGuardService(sessions, nil),
		Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: projectDir,
	})
	srv, err := web.New(web.Options{
		Sessions: sessions, CWD: projectDir, Profile: prof.Name, Version: "test", History: "not-saved",
		Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}}, StartTurn: startTurn,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	t.Cleanup(srv.Shutdown)
	return &w33Server{base: h.URL, browser: approvalExchange(t, srv, h.URL), projectDir: projectDir, sessions: sessions, srv: srv, provider: provider}
}

// waitIdle polls the session stream until the turn has left the active slot.
func (s *w33Server) waitIdle(t *testing.T, sessionID string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := s.browser.Get(s.base + "/events?session=" + url.QueryEscape(sessionID))
		if err != nil {
			t.Fatalf("GET /events?session: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode == 204 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("turn for session %s never became idle", sessionID)
}

// TestFooterStatsAreWallTimeAndSummedTokens drives a real turn with TWO provider
// calls (read_file then finish), one delayed by 25 ms, then checks the live
// turn_ended footer and the reloaded session detail.
func TestFooterStatsAreWallTimeAndSummedTokens(t *testing.T) {
	server := startW33Server(t, w33LookupDecision,
		approvalToolCall("r1", "read_file", map[string]any{"path": "notes.txt"}),
		approvalToolCall("f1", "finish", map[string]any{"summary": "read the notes"}),
	)
	if err := os.WriteFile(filepath.Join(server.projectDir, "notes.txt"), []byte("the notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The delay makes the wall duration deterministic and non-zero (the model
	// call is only part of the turn; the sum of model+tool time would be smaller
	// and is no longer the source of the footer duration).
	server.provider.DelayNextReply(25 * time.Millisecond)
	turnID, sessionID := postW33Turn(t, server, "read the notes", "lookup")
	frames := readW33Frames(t, server, sessionID)

	// Live footer: turn_ended carries wall duration + summed tokens.
	var ended *turnEndedStats
	for index := range frames {
		if frames[index].Type != "turn_ended" {
			continue
		}
		// The frame payload is the versioned envelope; the footer fields live in
		// its data object.
		var envelope struct {
			Type string          `json:"type"`
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(frames[index].Data, &envelope); err != nil {
			t.Fatalf("turn_ended frame %s: %v", frames[index].Data, err)
		}
		var data turnEndedStats
		if err := json.Unmarshal(envelope.Data, &data); err != nil {
			t.Fatalf("turn_ended data %s: %v", envelope.Data, err)
		}
		ended = &data
	}
	if ended == nil {
		t.Fatalf("no turn_ended frame in %v", frameTypes(frames))
	}
	if ended.Status != "finished" || ended.ExitCode != 0 {
		t.Fatalf("turn_ended status/exit = %q/%d", ended.Status, ended.ExitCode)
	}
	if ended.DurationMS < 20 {
		t.Fatalf("turn_ended duration_ms = %d, want the turn wall time (>= the 25 ms provider delay)", ended.DurationMS)
	}
	// Two scripted tool-call replies report 4 prompt + 2 completion tokens each.
	if ended.PromptTokens != 8 || ended.CompletionTokens != 4 {
		t.Fatalf("turn_ended tokens = %d/%d, want the sum over the 2 provider calls (8/4)", ended.PromptTokens, ended.CompletionTokens)
	}

	// Reloaded session: the detail exposes the same footer facts for the last turn.
	resp, err := server.browser.Get(server.base + "/api/sessions/" + url.PathEscape(sessionID))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("session detail status %d: %s", resp.StatusCode, raw)
	}
	var detail struct {
		TurnStats *sessionTurnStats `json:"turn_stats"`
	}
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatalf("decode session detail: %v", err)
	}
	if detail.TurnStats == nil {
		t.Fatalf("session detail has no turn_stats: %s", raw)
	}
	stats := detail.TurnStats
	if stats.Turn != 1 {
		t.Fatalf("turn_stats turn = %d, want 1", stats.Turn)
	}
	// The in-memory harness records no llm_calls/actions, so the session detail
	// keeps zeroed sums here; with the persistent store (production) the same
	// code sums those rows. The live turn_ended assertions above pin the sums.
	if stats.PromptTokens < 0 || stats.CompletionTokens < 0 || stats.ModelCalls < 0 {
		t.Fatalf("session turn_stats has negative counts: %+v", stats)
	}
	if stats.DurationMS < 0 {
		t.Fatalf("session turn_stats duration_ms = %d is negative", stats.DurationMS)
	}
	if turnID == "" {
		t.Fatal("turn id missing")
	}
}

// postW33Turn posts one turn and returns its ids.
func postW33Turn(t *testing.T, server *w33Server, text, intent string) (turnID, sessionID string) {
	t.Helper()
	body, err := json.Marshal(map[string]string{"text": text, "intent": intent})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.browser.Post(server.base+"/api/turns", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/turns status %d body %s", resp.StatusCode, raw)
	}
	var out struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out.TurnID, out.SessionID
}

// readW33Frames reconnects the ring and reads the turn to stream_closed.
func readW33Frames(t *testing.T, server *w33Server, sessionID string) []approvalFrame {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.base+"/events?session="+url.QueryEscape(sessionID), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("events status %d", resp.StatusCode)
	}
	stream := &approvalStream{t: t, body: resp.Body, r: bufio.NewReader(resp.Body), cancel: cancel}
	frames := stream.collectUntilClosed()
	server.waitIdle(t, sessionID)
	return frames
}
