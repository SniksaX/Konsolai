package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/turn"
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

// historyRoutes registers the history management routes. They are method
// specific so the existing GET /api/sessions/{id} detail route keeps answering
// GET; DELETE and PATCH only ever reach the handlers below. The phase-2 glue
// calls this from Server.routes, so every route stays behind the key,
// Host/Origin and CSP middleware.
func (s *Server) historyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("DELETE /api/sessions/{id}", s.deleteSession)
	mux.HandleFunc("PATCH /api/sessions/{id}", s.renameSession)
	mux.HandleFunc("GET /api/sessions/clear", s.clearHistoryInfo)
	mux.HandleFunc("POST /api/sessions/clear", s.clearHistory)
}

// historyManager resolves the configured session service (it carries the
// history methods in session.Service), or false when no store is wired.
func (s *Server) historyManager() (session.Service, bool) {
	if s == nil || s.opts.Sessions == nil {
		return nil, false
	}
	return s.opts.Sessions, true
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
	if team.InUse(turn.TeamSessionDir(id)) {
		writeError(w, http.StatusConflict, "busy", "another Konsolai works with this team; stop it before deleting")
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
	s.forgetSession(id)
	// A deleted session must not survive in the local last-session file either.
	_ = memory.ClearLast()
	w.WriteHeader(http.StatusNoContent)
}

// renameSession updates one session's title and/or page approval mode. Either
// field may be present (not both required); the response echoes the stored
// title and mode, and the listed sessions and the detail route read the same
// row. The historical title-only request keeps its behaviour and messages.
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
		Title        *string `json:"title"`
		ApprovalMode *string `json:"approval_mode"`
		Model        *string `json:"model"`
		SubAgents    *string `json:"sub_agents"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1))
	if err := dec.Decode(&body); err != nil || (body.Title == nil && body.ApprovalMode == nil && body.Model == nil && body.SubAgents == nil) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid title request")
		return
	}
	if body.ApprovalMode != nil && !session.ValidApprovalMode(*body.ApprovalMode) {
		writeError(w, http.StatusBadRequest, "bad_request", `approval_mode must be "ask" or "all_safe"`)
		return
	}
	model, refused := s.checkChoice(body.Model, body.SubAgents)
	if refused != "" {
		writeError(w, http.StatusBadRequest, "bad_request", refused)
		return
	}
	if body.Title != nil {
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
		if _, err := hm.RenameSession(r.Context(), s.opts.Profile, id, title); err != nil {
			s.writeSessionPatchError(w, "rename session", err)
			return
		}
	}
	if body.ApprovalMode != nil {
		if err := hm.SetSessionApprovalMode(r.Context(), id, *body.ApprovalMode); err != nil {
			s.writeSessionPatchError(w, "set session approval mode", err)
			return
		}
		// G1: the session selector switches that session's RUNNING turn too (the
		// next question follows the new mode); another session's turn is
		// untouched because the manager lookup is keyed by this session id.
		if live := s.runningTurnForSession(id); live != nil {
			s.setTurnApprovalMode(live, *body.ApprovalMode == session.ApprovalModeAllSafe)
		}
	}
	stored, err := hm.SessionByID(r.Context(), id)
	if err != nil {
		s.writeSessionPatchError(w, "read session after patch", err)
		return
	}
	if body.Model != nil || body.SubAgents != nil {
		if err := s.patchChoice(r.Context(), id, model, body.SubAgents); err != nil {
			s.writeSessionPatchError(w, "save the choice of a session", err)
			return
		}
	}
	answer := map[string]any{"id": id, "title": stored.Title, "approval_mode": stored.ApprovalMode}
	s.addChoice(r.Context(), id, answer)
	writeJSON(w, http.StatusOK, answer)
}

// writeSessionPatchError maps one PATCH session failure: a missing row is 404,
// everything else is a logged 500 with a stable generic message.
func (s *Server) writeSessionPatchError(w http.ResponseWriter, op string, err error) {
	if errors.Is(err, session.ErrSessionNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	s.logHistoryError(op, err)
	writeError(w, http.StatusInternalServerError, "internal", "could not update session")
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
	if scope == clearScopeAll {
		busy, err := turn.TeamsKeepHistory(r.Context(), hm, s.opts.Profile)
		if err != nil {
			s.logHistoryError("clear history", err)
			writeError(w, http.StatusInternalServerError, "internal", "could not clear history")
			return
		}
		if busy {
			writeError(w, http.StatusConflict, "busy", "a team works in another Konsolai; stop it before clearing history")
			return
		}
	}
	dropRuns := turn.ClearTeamRuns(r.Context(), hm)
	counts, err := hm.ClearSessions(r.Context(), s.opts.Profile, s.opts.CWD, scope == clearScopeAll, body.IncludeFacts)
	if err != nil {
		s.logHistoryError("clear history", err)
		writeError(w, http.StatusInternalServerError, "internal", "could not clear history")
		return
	}
	for _, id := range turn.HeldSessions() {
		if _, err := hm.SessionByID(r.Context(), id); err != nil {
			turn.DropHeld(id)
		}
	}
	if err := dropRuns(r.Context()); err != nil {
		s.logHistoryError("the files of teams", err)
	}
	// Clearing history also clears the on-disk carry-over source; the web turn
	// itself never reads it (FullHistory), but nothing may bring the content back.
	_ = memory.ClearLast()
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
