package web_test

// WEB-31: the specific exit-5 reason (last failing check + exit code) reaches
// turn_ended, the stored last_reason and the trace turn-end line.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	var buf bytes.Buffer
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
