package web

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// chatsProject is the group of the chats where sessions are shown by project.
const chatsProject = "Chats"

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/sessions/{id}/open-folder", s.openChatInFolder)
		mux.HandleFunc("/api/sessions/{id}/open-folder", fileMethodNotAllowed)
	})
}

// newSessionRow is the list row of a session.
func newSessionRow(row store.Session) sessionRow {
	return sessionRow{
		ID: row.ID, Kind: row.Kind, Title: row.Title, Status: row.Status,
		AgeMS:        time.Since(row.LastActivity).Milliseconds(),
		UpdatedAt:    row.LastActivity.UTC().Format(time.RFC3339),
		ApprovalMode: row.ApprovalMode, LastReason: row.LastReason,
	}
}

// chatRows lists the chats, newest first.
func (s *Server) chatRows(r *http.Request) ([]sessionRow, error) {
	out := []sessionRow{}
	if s.opts.Sessions == nil {
		return out, nil
	}
	rows, err := s.opts.Sessions.SessionsOfKind(r.Context(), s.opts.Profile, store.KindChat, "", workspaceSessionCap)
	for _, row := range rows {
		out = append(out, newSessionRow(row.Session))
	}
	return out, err
}

// openChatInFolder answers POST /api/sessions/{id}/open-folder {workspace}: the
// chat becomes a code session in that folder and keeps its messages. The folder
// passes the same checks as that of every turn.
func (s *Server) openChatInFolder(w http.ResponseWriter, r *http.Request) {
	hm, ok := s.historyManager()
	if !ok {
		writeError(w, http.StatusNotImplemented, "internal", historyNotWired)
		return
	}
	id := r.PathValue("id")
	sess, err := hm.SessionByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	var body struct {
		Workspace string `json:"workspace"`
	}
	if err := decodeProjectPrefsBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid request")
		return
	}
	const inFolder = "this session is in a folder already"
	if sess.Kind != store.KindChat {
		writeError(w, http.StatusConflict, "conflict", inFolder)
		return
	}
	folder, pathErr := s.resolveWorkspacePath(body.Workspace)
	if pathErr != nil {
		pathErr.write(w)
		return
	}
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	if s.turns[id] != nil {
		writeError(w, http.StatusConflict, "busy", "a turn is running in this session; stop it first")
		return
	}
	var projectID *int64
	if s.opts.ProjectID != nil {
		projectID = s.opts.ProjectID(r.Context(), folder)
	}
	err = hm.OpenInFolder(r.Context(), s.opts.Profile, id, folder, projectID)
	if errors.Is(err, session.ErrNotChat) {
		writeError(w, http.StatusConflict, "conflict", inFolder)
		return
	}
	if err == nil {
		sess, err = hm.SessionByID(r.Context(), id)
	}
	if err != nil {
		s.writeSessionPatchError(w, "open chat in folder", err)
		return
	}
	writeJSON(w, http.StatusOK, newSessionRow(sess))
}

// checkKind says why a turn cannot have the kind it asks for, or "".
func (req TurnRequest) checkKind() string {
	switch req.Kind {
	case "", store.KindCode:
	case store.KindChat:
		if req.SessionID == "" && strings.TrimSpace(req.Workspace) != "" {
			return "a chat has no workspace"
		}
	default:
		return "unknown kind"
	}
	return ""
}
