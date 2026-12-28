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

// A server that stops waits for the turn that still stores its end, with a
// limit, and starts no other.
func TestShutdownWaitsForTheTurn(t *testing.T) {
	started, store := make(chan struct{}), make(chan struct{})
	srv, err := New(Options{
		Sessions: session.NewMemory(session.MemoryOptions{}), CWD: t.TempDir(), Profile: "p", Token: "exchange-token",
		StartTurn: func(ctx context.Context, _ TurnRequest, _ event.Sink, _ interaction.Interactor) turn.Result {
			close(started)
			<-ctx.Done()
			<-store
			return turn.Result{ExitCode: 130}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	c, base := exchange(t, srv.Handler())
	post := func() int {
		t.Helper()
		resp := do(t, base, c, http.MethodPost, "/api/turns", strings.NewReader(`{"text":"wait"}`))
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := post(); code != http.StatusCreated {
		t.Fatalf("turn %d", code)
	}
	<-started
	srv.Shutdown()
	if srv.waitTurns(20 * time.Millisecond) {
		t.Error("it did not wait for the turn")
	}
	if code := post(); code != http.StatusServiceUnavailable {
		t.Errorf("a turn during the stop: %d", code)
	}
	close(store)
	if !srv.waitTurns(time.Minute) {
		t.Error("the turn has not ended")
	}
}
