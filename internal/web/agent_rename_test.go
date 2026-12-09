package web

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// TestRenameAgentRoute renames one agent of a running turn by id: 200 with
// the stored name, 404 for an unknown agent, a malformed id or another turn,
// 400 for a name that is refused or a bad body.
func TestRenameAgentRoute(t *testing.T) {
	names := scout.NewAgentNames()
	names.Assign("a1", "find the config loader")
	names.Assign("a2", "list the http routes")
	release := make(chan struct{})
	attached := make(chan struct{})
	start := func(ctx context.Context, req TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
		sink.(turn.ScoutRenameAttacher).AttachScoutRename(names.Rename)
		close(attached)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return turn.Result{}
	}
	_, client, base := newTestServer(t, start)
	out := doJSON(t, client, http.MethodPost, base+"/api/turns", `{"text":"scout it"}`, 201)
	turnID, _ := out["turn_id"].(string)
	select {
	case <-attached:
	case <-time.After(10 * time.Second):
		t.Fatal("the turn never attached its rename")
	}
	route := base + "/api/turns/" + turnID + "/agents/"
	got := doJSON(t, client, http.MethodPost, route+"a1/rename", `{"name":"Config Reader"}`, http.StatusOK)
	if got["agent"] != "a1" || got["name"] != "config-reader" || names.Name("a1") != "config-reader" {
		t.Fatalf("rename reply %v, stored %q", got, names.Name("a1"))
	}
	doJSON(t, client, http.MethodPost, route+"a2/rename", `{"name":"config-reader"}`, http.StatusBadRequest)
	doJSON(t, client, http.MethodPost, route+"a2/rename", `{"name":"  "}`, http.StatusBadRequest)
	doJSON(t, client, http.MethodPost, route+"a2/rename", `not json`, http.StatusBadRequest)
	doJSON(t, client, http.MethodPost, route+"a9/rename", `{"name":"x"}`, http.StatusNotFound)
	doJSON(t, client, http.MethodPost, route+"../rename", `{"name":"x"}`, http.StatusNotFound)
	doJSON(t, client, http.MethodPost, base+"/api/turns/nope/agents/a1/rename", `{"name":"x"}`, http.StatusNotFound)
	doJSON(t, client, http.MethodGet, route+"a1/rename", ``, http.StatusMethodNotAllowed)
	close(release)
}
