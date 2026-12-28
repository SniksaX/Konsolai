package web

import (
	"net/http"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// chatsProject is the group of the chats where sessions are shown by project.
const chatsProject = "Chats"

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
	s.addProjects(r.Context(), out)
	return out, err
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
