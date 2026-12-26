package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/turn"
)

const nothingHeld = "There is nothing to bring back: the changes are gone, or another turn has started since."

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/sessions/{id}/bring-back", s.bringBack)
	})
}

// bringBack opens the question about the changes of the session's last turn
// again, after the user kept nothing. It goes through the start path of every
// turn, so the same checks and the same answer apply.
func (s *Server) bringBack(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.opts.Sessions == nil || s.opts.StartTurn == nil || id == "" || strings.Contains(id, "/") {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	s.startTurn(w, r, TurnRequest{
		SessionID: id, BringBack: true,
		ReuseUserMessage: true, // the user wrote nothing
		BeforeStart: func(context.Context) (int, string, string) {
			if !turn.HasHeld(id) {
				return http.StatusConflict, "conflict", nothingHeld
			}
			return 0, "", ""
		},
	})
}

// asksToKeep reports the open question about the changes of the turn.
func (lt *liveTurn) asksToKeep() bool {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	for _, p := range lt.pending {
		if p.q.Kind == interaction.KeepFiles {
			return true
		}
	}
	return false
}
