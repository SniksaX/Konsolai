package web

// GET /api/files/read?workspace=<abs>&path=<rel>
//
// Opens a file picked with @ in the composer in the right panel. Like the
// mention list it is keyed by the workspace, not a session, so a new session
// opens a file before it has an id. The workspace passes the Open folder check
// and the path the session file route's confinement (relative only, symlinks
// resolved inside the workspace, no .git, no sensitive file, one generic 400).
// Read-only and human-only: no model tool reaches it, and the answer is the
// session file payload.

import (
	"net/http"

	"github.com/SniksaX/Konsolai/internal/trace"
)

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/files/read", s.workspaceFileHTTP)
		mux.HandleFunc("/api/files/read", fsMethodNotAllowed)
	})
}

func (s *Server) workspaceFileHTTP(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	root, wsErr := s.resolveWorkspacePath(query.Get("workspace"))
	if wsErr != nil {
		wsErr.write(w)
		return
	}
	resolved, rel, pathErr := s.resolveSessionFile(root, query.Get("path"))
	if pathErr != nil {
		writeError(w, pathErr.status, pathErr.code, pathErr.text)
		return
	}
	payload, pathErr := readSessionFile(resolved, rel)
	if pathErr != nil {
		writeError(w, pathErr.status, pathErr.code, pathErr.text)
		return
	}
	// Path and size only: this trace line must never carry contents.
	trace.Info("file", "read", "path", rel, "size", payload.Size)
	writeJSON(w, http.StatusOK, payload)
}
