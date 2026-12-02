package web

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/turn"
)

func blockingServer(t *testing.T) (*Server, chan struct{}) {
	t.Helper()
	started := make(chan struct{}, 1)
	srv, err := New(Options{
		Sessions: session.NewMemory(session.MemoryOptions{}), CWD: "/tmp/project", Profile: "p",
		Port: 0, Token: "exchange-token",
		StartTurn: func(ctx context.Context, _ TurnRequest, _ event.Sink, _ interaction.Interactor) turn.Result {
			started <- struct{}{}
			<-ctx.Done()
			return turn.Result{ExitCode: 130}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return srv, started
}

func stringsReader(s string) *strings.Reader { return strings.NewReader(s) }

func TestShutdownCancelsActiveTurn(t *testing.T) {
	srv, started := blockingServer(t)
	c, base := exchange(t, srv.Handler())
	resp := do(t, base, c, http.MethodPost, "/api/turns", stringsReader(`{"text":"wait"}`))
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("turn %d", resp.StatusCode)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("turn did not start")
	}
	srv.Shutdown()
	deadline := time.After(2 * time.Second)
	for {
		srv.turnMu.Lock()
		active := len(srv.turns) > 0
		srv.turnMu.Unlock()
		if !active {
			break
		}
		select {
		case <-deadline:
			t.Fatal("active turn was not cancelled")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestPageFlowHasNoPlaceholder501(t *testing.T) {
	srv, _ := blockingServer(t)
	c, base := exchange(t, srv.Handler())
	for _, path := range []string{"/", "/assets/app.css", "/api/bootstrap", "/api/sessions"} {
		resp := do(t, base, c, http.MethodGet, path, nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d", path, resp.StatusCode)
		}
	}
	resp := do(t, base, c, http.MethodGet, "/events?session=none", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("events: %d", resp.StatusCode)
	}
}
