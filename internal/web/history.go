package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/SniksaX/Konsolai/internal/session"
)

// The page history contract. The confirm phrases are returned by
// GET /api/sessions/clear so the page shows exactly what the server expects;
// the prose lives in docs/web-api.md (Track D) and docs/commands.md (terminal).
const (
	clearScopeProject = "project"
	clearScopeAll     = "all"

	clearConfirmProject = "clear project history"
	clearConfirmAll     = "clear all history"

	historyNotWired = "history is not wired in this adapter yet"
)

// historyService is the phase-1 seam to the session history methods. Phase 2
// adds DeleteSession/ClearSessions/RenameSession to session.Service; this local
// interface keeps the adapter testable with both backends until then.
type historyService interface {
	DeleteSession(ctx context.Context, profile, id string) (session.HistoryCounts, error)
	ClearSessions(ctx context.Context, profile, cwd string, all, includeFacts bool) (session.HistoryCounts, error)
	RenameSession(ctx context.Context, profile, id, title string) (string, error)
}

// historyRoutes registers the history management routes. They are method
// specific so the existing GET /api/sessions/{id} detail route keeps answering
// GET; DELETE and PATCH only ever reach the handlers below. The phase-2 glue
// calls this from Server.routes, so every route stays behind the token/cookie,
// Host/Origin and CSP middleware.
func (s *Server) historyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("DELETE /api/sessions/{id}", s.deleteSession)
	mux.HandleFunc("PATCH /api/sessions/{id}", s.renameSession)
	mux.HandleFunc("GET /api/sessions/clear", s.clearHistoryInfo)
	mux.HandleFunc("POST /api/sessions/clear", s.clearHistory)
}

// historyManager resolves the session history surface of the configured
// session service.
func (s *Server) historyManager() (historyService, bool) {
	if s == nil || s.opts.Sessions == nil {
		return nil, false
	}
	hm, ok := s.opts.Sessions.(historyService)
	return hm, ok
}

// deleteSession removes one session and its transcript rows. The session that
// owns the running turn cannot be deleted (409); a turn on another session does
// not block it. Facts are never deleted here.
func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	hm, ok := s.historyManager()
	if !ok {
		writeError(w, http.StatusNotImplemented, "internal", historyNotWired)
		return
	}
	id := r.PathValue("id")
	if id == "" || strings.Contains(id, "/") {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	if s.activeTurnForSession(id) != nil {
		writeError(w, http.StatusConflict, "busy", "a turn is running in this session; stop it before deleting")
		return
	}
	if _, err := hm.DeleteSession(r.Context(), s.opts.Profile, id); err != nil {
		if errors.Is(err, session.ErrSessionNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "session not found")
			return
		}
		s.logHistoryError("delete session", err)
		writeError(w, http.StatusInternalServerError, "internal", "could not delete session")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// renameSession changes only one session's title. The normalized title is
// echoed; the listed sessions and the detail route read the same row.
func (s *Server) renameSession(w http.ResponseWriter, r *http.Request) {
	hm, ok := s.historyManager()
	if !ok {
		writeError(w, http.StatusNotImplemented, "internal", historyNotWired)
		return
	}
	id := r.PathValue("id")
	if id == "" || strings.Contains(id, "/") {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	var body struct {
		Title *string `json:"title"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1))
	if err := dec.Decode(&body); err != nil || body.Title == nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid title request")
		return
	}
	title, err := session.CleanSessionTitle(*body.Title)
	switch {
	case errors.Is(err, session.ErrEmptyTitle):
		writeError(w, http.StatusBadRequest, "bad_request", "title is required (1-120 characters)")
		return
	case errors.Is(err, session.ErrTitleTooLong):
		writeError(w, http.StatusBadRequest, "bad_request", "title is too long (max 120 characters)")
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, "bad_request", "invalid title request")
		return
	}
	stored, err := hm.RenameSession(r.Context(), s.opts.Profile, id, title)
	if err != nil {
		if errors.Is(err, session.ErrSessionNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "session not found")
			return
		}
		s.logHistoryError("rename session", err)
		writeError(w, http.StatusInternalServerError, "internal", "could not rename session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "title": stored})
}

// clearScopeRow is one scope row of the clear metadata response.
type clearScopeRow struct {
	Scope   string `json:"scope"`
	Confirm string `json:"confirm"`
}

// clearHistoryInfo is the clear dialog's metadata: the exact scope values and
// the exact confirmation phrase each one expects. It never mutates anything.
func (s *Server) clearHistoryInfo(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.historyManager(); !ok {
		writeError(w, http.StatusNotImplemented, "internal", historyNotWired)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scopes": []clearScopeRow{
			{Scope: clearScopeProject, Confirm: clearConfirmProject},
			{Scope: clearScopeAll, Confirm: clearConfirmAll},
		},
		"include_facts_default": false,
		"facts":                 "kept unless include_facts is true",
	})
}

// clearHistoryCounts is the deleted-row report of one clear.
type clearHistoryCounts struct {
	Sessions     int64 `json:"sessions"`
	Messages     int64 `json:"messages"`
	Actions      int64 `json:"actions"`
	FileChanges  int64 `json:"file_changes"`
	TurnStats    int64 `json:"turn_stats"`
	UserFacts    int64 `json:"user_facts"`
	ProjectFacts int64 `json:"project_facts"`
}

// clearHistory clears one history scope after the typed confirmation phrase.
// It is idle-only: a running turn blocks it with 409 so a clear can never
// interleave with the turn that is writing the same store.
func (s *Server) clearHistory(w http.ResponseWriter, r *http.Request) {
	hm, ok := s.historyManager()
	if !ok {
		writeError(w, http.StatusNotImplemented, "internal", historyNotWired)
		return
	}
	var body struct {
		Scope        string `json:"scope"`
		IncludeFacts bool   `json:"include_facts"`
		Confirm      string `json:"confirm"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1))
	if err := dec.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid clear request")
		return
	}
	scope := strings.TrimSpace(body.Scope)
	var expected string
	switch scope {
	case clearScopeProject:
		expected = clearConfirmProject
	case clearScopeAll:
		expected = clearConfirmAll
	default:
		writeError(w, http.StatusBadRequest, "bad_request", `scope must be "project" or "all"`)
		return
	}
	if strings.TrimSpace(body.Confirm) != expected {
		writeError(w, http.StatusBadRequest, "bad_request",
			fmt.Sprintf("confirmation phrase does not match; type %q", expected))
		return
	}
	if s.activeTurnView() != nil {
		writeError(w, http.StatusConflict, "busy", "a turn is active in this process; stop it before clearing history")
		return
	}
	counts, err := hm.ClearSessions(r.Context(), s.opts.Profile, s.opts.CWD, scope == clearScopeAll, body.IncludeFacts)
	if err != nil {
		s.logHistoryError("clear history", err)
		writeError(w, http.StatusInternalServerError, "internal", "could not clear history")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scope":         scope,
		"include_facts": body.IncludeFacts,
		"deleted": clearHistoryCounts{
			Sessions: counts.Sessions, Messages: counts.Messages, Actions: counts.Actions,
			FileChanges: counts.FileChanges, TurnStats: counts.TurnStats,
			UserFacts: counts.UserFacts, ProjectFacts: counts.ProjectFacts,
		},
	})
}

// logHistoryError writes the full history failure to the server log; the HTTP
// body only carries the stable generic message.
func (s *Server) logHistoryError(op string, err error) {
	logw := s.opts.LogWriter
	if logw == nil {
		logw = os.Stderr
	}
	fmt.Fprintf(logw, "konsolai web: %s: %v\n", op, err)
}
