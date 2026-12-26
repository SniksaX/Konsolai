package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/SniksaX/Konsolai/internal/turn"
)

const nothingToStart = "There is nothing to start: the last turn named no app, or its changes are gone."

const noDevVersion = "This app has no dev version, or Konsolai does not know the app any more."

const nothingToStartAgain = "This app cannot be started again: it still runs, or Konsolai does not know it any more."

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/apps", s.listApps)
		mux.HandleFunc("/api/apps", fileMethodNotAllowed)
		mux.HandleFunc("POST /api/apps/{id}/stop", s.stopApp)
		mux.HandleFunc("/api/apps/{id}/stop", fileMethodNotAllowed)
		mux.HandleFunc("GET /api/apps/{id}/output", s.appOutput)
		mux.HandleFunc("/api/apps/{id}/output", fileMethodNotAllowed)
		mux.HandleFunc("POST /api/sessions/{id}/start-app", s.startApp)
	})
}

func (s *Server) listApps(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"apps": s.opts.Apps.List()})
}

// stopApp ends an app, or takes one that ended from the list.
func (s *Server) stopApp(w http.ResponseWriter, r *http.Request) {
	if !s.opts.Apps.Stop(r.PathValue("id")) {
		writeError(w, http.StatusNotFound, "not_found", "app not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) appOutput(w http.ResponseWriter, r *http.Request) {
	text, truncated, ok := s.opts.Apps.Output(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "app not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"output": text, "truncated": truncated})
}

// startApp asks about the start command of the session's last turn, and starts
// the app after a yes. Like bringBack it goes through the start path of every
// turn. The command is the stored one: the request has none. "?again=ID" asks
// about an app that ended instead, with the command it had, and "?dev=ID" about
// the dev version of an app, with the command of its project.
func (s *Server) startApp(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.opts.Sessions == nil || s.opts.StartTurn == nil || id == "" || strings.Contains(id, "/") {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	again, dev := r.URL.Query().Get("again"), r.URL.Query().Get("dev")
	s.startTurn(w, r, TurnRequest{
		SessionID: id, StartApp: true, StartAgain: again, StartDev: dev,
		ReuseUserMessage: true, // the user wrote nothing
		BeforeStart: func(ctx context.Context) (int, string, string) {
			if dev != "" {
				if _, ok := s.opts.Apps.Dev(dev); !ok {
					return http.StatusConflict, "conflict", noDevVersion
				}
				return 0, "", ""
			}
			if again != "" {
				if _, ok := s.opts.Apps.Again(again); !ok {
					return http.StatusConflict, "conflict", nothingToStartAgain
				}
				return 0, "", ""
			}
			if _, ok := turn.StoredStart(ctx, s.opts.Sessions, id); !ok || s.opts.Apps == nil {
				return http.StatusConflict, "conflict", nothingToStart
			}
			return 0, "", ""
		},
	})
}
