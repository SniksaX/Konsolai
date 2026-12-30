package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/undo"
)

// The R2 regenerate contract: GET reports whether the selected session's last
// answer can be replaced; POST deletes the stored tail of that answer, keeps the
// last user row, and starts a new turn that replays that user message without
// appending a second one. undo_files=true first runs the same file restore the
// /undo command uses (internal/undo), so a regenerate never rewrites the user's
// files silently. The routes are registered by this file's init through the
// package-level extraRoutes seam, so Server.routes stays untouched.
func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		s.registerRegenerateRoutes(mux)
	})
}

// registerRegenerateRoutes mounts the two method-specific regenerate routes. The
// method is part of the pattern, so the legacy GET /api/sessions/{id} and the
// history PATCH route keep answering their own methods.
func (s *Server) registerRegenerateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/sessions/{id}/regenerate", s.regenerateInfo)
	mux.HandleFunc("POST /api/sessions/{id}/regenerate", s.regenerate)
}

// regenerateInfo answers GET /api/sessions/{id}/regenerate: the last stored user
// message, how many files the replaced answer changed, and the process running
// state. The session's own running turn answers 409, exactly like the POST.
func (s *Server) regenerateInfo(w http.ResponseWriter, r *http.Request) {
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
		writeError(w, http.StatusConflict, "busy", "a turn is running in this session; stop it first")
		return
	}
	sess, err := hm.SessionByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	point, err := hm.RegeneratePoint(r.Context(), s.opts.Profile, id)
	if err == nil && sess.TeamID != nil {
		err = session.ErrNoLastUserMessage // a team gets a new message instead
	}
	switch {
	case errors.Is(err, session.ErrNoLastUserMessage):
		// A session without a user message is readable but not regenerable.
		writeJSON(w, http.StatusOK, map[string]any{
			"can_regenerate": false, "running": s.activeTurnView() != nil,
			"last_user_message": "", "files_changed": 0,
		})
		return
	case errors.Is(err, session.ErrSessionNotFound):
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	case err != nil:
		s.logHistoryError("regenerate info", err)
		writeError(w, http.StatusInternalServerError, "internal", "could not regenerate")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"can_regenerate": true, "running": s.activeTurnView() != nil,
		"last_user_message": said(point.LastUserText), "files_changed": point.FilesChanged,
	})
}

// regenerate answers POST /api/sessions/{id}/regenerate: it optionally undoes
// the last answer's files and deletes the answer's stored tail atomically with
// the start of the new turn. The turn goes through the shared turn manager's
// start path (Server.startTurnHTTP), so the per-session 409, the process cap 429
// and the session/workspace validation answer before anything is deleted; the
// destructive step runs in TurnRequest.BeforeStart under the manager's lock.
func (s *Server) regenerate(w http.ResponseWriter, r *http.Request) {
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
		UndoFiles bool `json:"undo_files"`
		// Model is the composer's model for the replayed turn, checked like a
		// new turn's; empty keeps the profile's main model.
		Model string `json:"model"`
		// SubAgents is TurnRequest.SubAgents.
		SubAgents string `json:"sub_agents"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1))
	if err := dec.Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid regenerate request")
		return
	}
	// The read-only point resolves the last user message the new turn replays
	// and rejects the two 404s before the manager lock is taken.
	point, err := hm.RegeneratePoint(r.Context(), s.opts.Profile, id)
	switch {
	case errors.Is(err, session.ErrNoLastUserMessage):
		writeError(w, http.StatusNotFound, "not_found", "no user message to regenerate")
		return
	case errors.Is(err, session.ErrSessionNotFound):
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	case err != nil:
		s.logHistoryError("regenerate point", err)
		writeError(w, http.StatusInternalServerError, "internal", "could not regenerate")
		return
	}
	var sess store.Session
	if body.UndoFiles {
		sess, err = hm.SessionByID(r.Context(), id)
		if err != nil {
			writeError(w, http.StatusNotFound, "not_found", "session not found")
			return
		}
	}
	before := func(ctx context.Context) (int, string, string) {
		if body.UndoFiles {
			if status, code, message := s.undoLastAnswerFiles(ctx, sess); status != 0 {
				if status == http.StatusInternalServerError {
					s.logHistoryError("regenerate undo", errors.New(message))
				}
				return status, code, message
			}
		}
		if _, err := hm.DeleteRegenerateTail(ctx, s.opts.Profile, id); err != nil {
			switch {
			case errors.Is(err, session.ErrNoLastUserMessage):
				return http.StatusNotFound, "not_found", "no user message to regenerate"
			case errors.Is(err, session.ErrSessionNotFound):
				return http.StatusNotFound, "not_found", "session not found"
			default:
				s.logHistoryError("delete regenerate tail", err)
				return http.StatusInternalServerError, "internal", "could not regenerate"
			}
		}
		return 0, "", ""
	}
	// Replay the kept user message through the same turn manager start path the
	// POST /api/turns handler uses: the manager enforces the per-session and cap
	// rules, then BeforeStart runs the undo and the tail delete before the turn
	// is registered.
	s.startTurn(w, r, TurnRequest{
		Text: point.LastUserText, SessionID: id, Model: body.Model, SubAgents: body.SubAgents, ReuseUserMessage: true, BeforeStart: before,
		Pictures: llm.PicturesOf(point.LastUserAttachments),
	})
}

// undoLastAnswerFiles reverts the files the replaced answer changed, using the
// same restore primitives as the /undo command. All files are checked before the
// first one is written. A file or folder the user changed since the answer is
// never overwritten: that is refused (400) instead. The recorded rows are
// deleted with the transcript tail afterwards, so no reverted marker is needed.
func (s *Server) undoLastAnswerFiles(ctx context.Context, sess store.Session) (int, string, string) {
	rows, err := s.opts.Sessions.RegenerateFileChanges(ctx, s.opts.Profile, sess.ID)
	if err != nil {
		if errors.Is(err, session.ErrNoLastUserMessage) {
			return http.StatusNotFound, "not_found", "no user message to regenerate"
		}
		return http.StatusInternalServerError, "internal", "could not regenerate"
	}
	base := sess.CWD
	if sess.ProjectID != nil {
		base = repo.Root(sess.CWD)
	}
	todo, err := undo.Plan(base, rows)
	var changed *undo.ChangedError
	switch {
	case errors.As(err, &changed) && changed.Folder:
		return http.StatusBadRequest, "bad_request", "the folder " + changed.Path + " was changed since the last answer; undo refused, delete it yourself if you do not need it"
	case errors.As(err, &changed):
		return http.StatusBadRequest, "bad_request", "the last answer's files were changed since; undo refused"
	case err != nil:
		return http.StatusBadRequest, "bad_request", "could not undo the last answer's files"
	}
	for _, row := range todo {
		if err := undo.Undo(base, row); err != nil {
			return http.StatusInternalServerError, "internal", "could not regenerate"
		}
	}
	return 0, "", ""
}
