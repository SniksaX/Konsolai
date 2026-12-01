package web_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// failingCreateSessions fails only the session creation, keeping every other
// session-service call working through the embedded in-memory backend.
type failingCreateSessions struct {
	session.Service
	err error
}

func (f failingCreateSessions) CreateSession(context.Context, store.NewSession) (string, error) {
	return "", f.err
}

// TestSessionCreateErrorIsRedacted pins the web 500 path: the body carries a
// short stable cause, never SQL, a connection string or a credential, while the
// full error is logged on the server's log writer.
func TestSessionCreateErrorIsRedacted(t *testing.T) {
	leak := `store: create session: ERROR: new row for relation "sessions" violates check constraint "sessions_mode_check" (SQLSTATE 23514); postgres://admin:hunter2@db.internal:5432/konsolai?sslmode=disable; password=hunter2`
	var log strings.Builder
	srv, err := web.New(web.Options{
		Sessions: failingCreateSessions{Service: session.NewMemory(session.MemoryOptions{}), err: errors.New(leak)},
		CWD:      "/tmp/project", Profile: "p", Version: "test", History: "not-saved", Approval: "ask",
		LogWriter: &log,
		StartTurn: func(context.Context, web.TurnRequest, event.Sink, interaction.Interactor) turn.Result {
			t.Fatal("a turn started even though its session row could not be created")
			return turn.Result{}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, httpSrv.URL)
	req, err := http.NewRequest(http.MethodPost, httpSrv.URL+"/api/turns", strings.NewReader(`{"text":"hey"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("session create failure: status %d", resp.StatusCode)
	}
	var apiErr struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&apiErr); err != nil {
		t.Fatal(err)
	}
	if apiErr.Error.Code != "internal" {
		t.Fatalf("error code %q", apiErr.Error.Code)
	}
	want := "could not create session: invalid session row"
	if apiErr.Error.Message != want {
		t.Fatalf("error message %q, want %q", apiErr.Error.Message, want)
	}
	for _, leaked := range []string{"hunter2", "postgres://", "db.internal", "password", "SQLSTATE", "pq:", "store:", "sessions_mode_check", "ERROR"} {
		if strings.Contains(apiErr.Error.Message, leaked) {
			t.Fatalf("error body leaks %q: %q", leaked, apiErr.Error.Message)
		}
	}
	if !strings.Contains(log.String(), leak) {
		t.Fatalf("full error not logged; log = %q", log.String())
	}
}
