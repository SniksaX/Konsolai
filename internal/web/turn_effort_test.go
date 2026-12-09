package web

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// TestTurnRequestEffort: the page's effort select reaches the turn request;
// an unknown preset is a 400 and starts nothing.
func TestTurnRequestEffort(t *testing.T) {
	got := make(chan string, 4)
	start := func(ctx context.Context, req TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
		got <- req.Effort
		return turn.Result{}
	}
	_, client, base := newTestServer(t, start)
	doJSON(t, client, http.MethodPost, base+"/api/turns", `{"text":"hi","effort":"max"}`, 201)
	select {
	case e := <-got:
		if e != "max" {
			t.Fatalf("effort %q, want max", e)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the turn never started")
	}
	doJSON(t, client, http.MethodPost, base+"/api/turns", `{"text":"hi","effort":"huge"}`, http.StatusBadRequest)
	select {
	case e := <-got:
		t.Fatalf("a refused effort started a turn (%q)", e)
	case <-time.After(200 * time.Millisecond):
	}
}
