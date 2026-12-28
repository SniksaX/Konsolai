package web

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// The R5 workspace list: GET /api/workspaces groups the recent sessions of the
// configured profile by their working directory, newest first, and always
// includes the server's own cwd so the page can offer "this folder" even before
// a session exists. The chats are in no folder, so they have a list of their
// own. It is read-only and needs no turn.
const workspaceSessionCap = 100

// workspaceJSON is one workspace row. Sessions use the same shape as the
// existing session list rows (sessionRow in server.go).
type workspaceJSON struct {
	// ID is the opaque project id the @ routes take instead of a path.
	ID           string       `json:"id"`
	Path         string       `json:"path"`
	Name         string       `json:"name"`
	LastActivity string       `json:"last_activity"`
	Current      bool         `json:"current"`
	Sessions     []sessionRow `json:"sessions"`
}

// workspaceOut pairs one wire row with the real timestamp the sort needs (the
// wire format is whole-second RFC3339).
type workspaceOut struct {
	workspaceJSON
	last time.Time
}

// workspaceGroup accumulates one cwd while the rows are grouped.
type workspaceGroup struct {
	path     string
	last     time.Time
	sessions []sessionRow
	times    []time.Time
}

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		s.registerWorkspaceRoutes(mux)
	})
}

// registerWorkspaceRoutes mounts GET /api/workspaces, with a JSON 405 fallback
// for the other methods.
func (s *Server) registerWorkspaceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/workspaces", s.workspacesHTTP)
	mux.HandleFunc("/api/workspaces", fsMethodNotAllowed)
}

// workspacesHTTP answers GET /api/workspaces.
func (s *Server) workspacesHTTP(w http.ResponseWriter, r *http.Request) {
	current := s.workspaceCurrent()
	groups := map[string]*workspaceGroup{}
	order := make([]string, 0, 8)

	if s.opts.Sessions != nil {
		rows, err := s.opts.Sessions.SessionsOfKind(r.Context(), s.opts.Profile, store.KindCode, current, workspaceSessionCap)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "could not list sessions")
			return
		}
		for _, row := range rows {
			path := filepath.Clean(row.CWD)
			group := groups[path]
			if group == nil {
				group = &workspaceGroup{path: path, sessions: make([]sessionRow, 0, 4)}
				groups[path] = group
				order = append(order, path)
			}
			if row.LastActivity.After(group.last) {
				group.last = row.LastActivity
			}
			group.sessions = append(group.sessions, sessionRow{
				ID: row.ID, Kind: row.Kind, Title: row.Title, Status: row.Status,
				AgeMS:        time.Since(row.LastActivity).Milliseconds(),
				UpdatedAt:    row.LastActivity.UTC().Format(time.RFC3339),
				ApprovalMode: row.ApprovalMode,
			})
			group.times = append(group.times, row.LastActivity)
		}
	}
	// The server cwd is always a workspace, even when it has no session yet.
	if groups[current] == nil {
		groups[current] = &workspaceGroup{path: current, sessions: make([]sessionRow, 0), last: time.Now()}
		order = append(order, current)
	}

	out := make([]workspaceOut, 0, len(order))
	for _, path := range order {
		group := groups[path]
		sortWorkspaceSessions(group)
		s.addProjects(r.Context(), group.sessions)
		last := group.last
		if last.IsZero() {
			last = time.Now()
		}
		out = append(out, workspaceOut{workspaceJSON{
			ID:   workspaceID(path),
			Path: path, Name: filepath.Base(path),
			LastActivity: last.UTC().Format(time.RFC3339),
			Current:      path == current,
			Sessions:     group.sessions,
		}, last})
	}
	// Recent first; the sort runs on the real timestamps (the wire format is
	// whole-second RFC3339), so two sessions in the same second keep the true
	// order. The current workspace wins a tie, then the path is deterministic.
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].last.Equal(out[j].last) {
			return out[i].last.After(out[j].last)
		}
		if out[i].Current != out[j].Current {
			return out[i].Current
		}
		return out[i].Path < out[j].Path
	})
	workspaces := make([]workspaceJSON, len(out))
	for i := range out {
		workspaces[i] = out[i].workspaceJSON
	}
	chats, err := s.chatRows(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not list sessions")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"current": current, "workspaces": workspaces, "chats": chats})
}

// workspaceCurrent is the server's own working directory, cleaned. A server
// built without an explicit cwd falls back to the process working directory.
func (s *Server) workspaceCurrent() string {
	cwd := s.opts.CWD
	if cwd == "" {
		if got, err := os.Getwd(); err == nil {
			cwd = got
		}
	}
	if cwd == "" {
		return "."
	}
	return filepath.Clean(cwd)
}

// sortWorkspaceSessions orders one workspace's sessions newest first; the row
// shapes stay aligned with their timestamps through the parallel times slice.
func sortWorkspaceSessions(group *workspaceGroup) {
	if len(group.sessions) < 2 {
		return
	}
	idx := make([]int, len(group.sessions))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(i, j int) bool {
		a, b := group.times[idx[i]], group.times[idx[j]]
		if !a.Equal(b) {
			return a.After(b)
		}
		return group.sessions[idx[i]].ID < group.sessions[idx[j]].ID
	})
	sessions := make([]sessionRow, len(group.sessions))
	times := make([]time.Time, len(group.times))
	for i, at := range idx {
		sessions[i] = group.sessions[at]
		times[i] = group.times[at]
	}
	group.sessions, group.times = sessions, times
}
