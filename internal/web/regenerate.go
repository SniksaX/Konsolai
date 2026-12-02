package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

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
	if _, err := hm.SessionByID(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	point, err := hm.RegeneratePoint(r.Context(), s.opts.Profile, id)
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
		"last_user_message": point.LastUserText, "files_changed": point.FilesChanged,
	})
}

// regenerate answers POST /api/sessions/{id}/regenerate: it optionally undoes
// the last answer's files, deletes the answer's stored tail, and starts the new
// turn through the same path POST /api/turns uses (so the process busy/cap
// answer is the shared one). Nothing is deleted when the request is refused
// before the mutation.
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
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1))
	if err := dec.Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid regenerate request")
		return
	}
	sess, err := hm.SessionByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	if s.activeTurnForSession(id) != nil {
		writeError(w, http.StatusConflict, "busy", "a turn is running in this session; stop it first")
		return
	}
	// The process runs one turn at a time. The turn manager owns the cap; this
	// pre-check keeps the destructive tail deletion from running when the turn
	// it would start cannot run.
	if s.activeTurnView() != nil {
		writeError(w, http.StatusConflict, "busy", "a turn is already running in this process")
		return
	}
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
	if body.UndoFiles {
		if status, code, message := s.undoLastAnswerFiles(r, sess); status != 0 {
			if status == http.StatusInternalServerError {
				s.logHistoryError("regenerate undo", errors.New(message))
			}
			writeError(w, status, code, message)
			return
		}
	}
	if _, err := hm.DeleteRegenerateTail(r.Context(), s.opts.Profile, id); err != nil {
		switch {
		case errors.Is(err, session.ErrNoLastUserMessage):
			writeError(w, http.StatusNotFound, "not_found", "no user message to regenerate")
		case errors.Is(err, session.ErrSessionNotFound):
			writeError(w, http.StatusNotFound, "not_found", "session not found")
		default:
			s.logHistoryError("delete regenerate tail", err)
			writeError(w, http.StatusInternalServerError, "internal", "could not regenerate")
		}
		return
	}
	// Replay the kept user message through the normal turn start: the process
	// busy/cap check, the session validation and the approval-mode default are
	// the same ones POST /api/turns applies.
	raw, err := json.Marshal(TurnRequest{
		Text: point.LastUserText, SessionID: id, ReuseUserMessage: true,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not regenerate")
		return
	}
	next := r.Clone(r.Context())
	next.Body = io.NopCloser(bytes.NewReader(raw))
	next.ContentLength = int64(len(raw))
	next.Header.Set("Content-Type", "application/json")
	s.startTurnHTTP(w, next)
}

// undoLastAnswerFiles reverts the files the replaced answer changed, using the
// same restore primitives as the /undo command. It never overwrites a file the
// user edited since the answer: that is refused (400) instead. The recorded
// rows are deleted with the transcript tail afterwards, so no reverted marker is
// needed.
func (s *Server) undoLastAnswerFiles(r *http.Request, sess store.Session) (int, string, string) {
	rows, err := s.opts.Sessions.RegenerateFileChanges(r.Context(), s.opts.Profile, sess.ID)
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
	for _, row := range rows {
		if row.UndoBlocked != "" {
			return http.StatusBadRequest, "bad_request", "could not undo the last answer's files"
		}
		content, err := undo.Current(base, row)
		if err != nil {
			return http.StatusBadRequest, "bad_request", "could not undo the last answer's files"
		}
		if !undo.Matches(content, row) {
			return http.StatusBadRequest, "bad_request", "the last answer's files were changed since; undo refused"
		}
		if row.ExistedBefore {
			err = undo.Restore(base, row)
		} else {
			err = undo.Remove(base, row)
		}
		if err != nil {
			return http.StatusInternalServerError, "internal", "could not regenerate"
		}
	}
	return 0, "", ""
}
