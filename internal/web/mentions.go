package web

// GET /api/files/mentions?project=<id>&q=<typed prefix>
//
// The completions of an @ mention in the composer: one folder level under the
// typed prefix, from the same listing as the terminal @ menu (.git and
// git-ignored entries hidden, sensitive files flagged). The route is keyed by
// the project, not a session, so a new session completes in the folder it
// will work in before it exists. The folder is never a path from the request:
// project is the id of a project the server knows (workspace_registry.go), and
// the listed folder never leaves it. Paths in the answer are relative.

import (
	"net/http"
	"path/filepath"
	"strings"

	"github.com/SniksaX/Konsolai/internal/repo"
)

// mentionsMax caps one answer; typing more of the name narrows the list.
const mentionsMax = 200

type mentionEntryJSON struct {
	Path      string `json:"path"`
	Dir       bool   `json:"dir"`
	Sensitive bool   `json:"sensitive"`
}

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/files/mentions", s.mentionsHTTP)
		mux.HandleFunc("/api/files/mentions", fsMethodNotAllowed)
	})
}

func (s *Server) mentionsHTTP(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	workspace, pathErr := s.resolveProject(r.Context(), query.Get("project"))
	if pathErr != nil {
		pathErr.write(w)
		return
	}
	typed := query.Get("q")
	if !mentionQueryAllowed(workspace, typed) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid mention")
		return
	}
	entries, capped := repo.MentionEntries(workspace, typed)
	out := make([]mentionEntryJSON, 0, len(entries))
	for _, entry := range entries {
		if len(out) == mentionsMax {
			capped = true
			break
		}
		out = append(out, mentionEntryJSON{Path: entry.Rel, Dir: entry.Dir, Sensitive: entry.Sensitive})
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": out, "capped": capped})
}

// mentionQueryAllowed refuses a typed prefix that is absolute, climbs with
// "..", reaches into .git, or names a folder whose real path (symlinks
// resolved) is outside the workspace. A folder that does not exist is allowed:
// it simply lists nothing.
func mentionQueryAllowed(workspace, typed string) bool {
	if strings.HasPrefix(typed, "/") || strings.ContainsRune(typed, '\\') || strings.ContainsRune(typed, 0) {
		return false
	}
	dirPart := ""
	if i := strings.LastIndex(typed, "/"); i >= 0 {
		dirPart = typed[:i]
	}
	if dirPart == "" {
		return true
	}
	for _, segment := range strings.Split(dirPart, "/") {
		if segment == ".." || segment == ".git" {
			return false
		}
	}
	real, err := filepath.EvalSymlinks(filepath.Join(workspace, filepath.FromSlash(dirPart)))
	if err != nil {
		return true
	}
	return fsContains(workspace, real)
}
