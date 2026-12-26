package web

// The projects the page may read files from. A folder is never taken from a
// request: the @ routes get an opaque project id and look the folder up here.
//
// A project is one of
//   - the folder `konsolai web` serves,
//   - a folder with a session in the configured profile (the rows of
//     GET /api/workspaces), or
//   - a folder the user opened with POST /api/workspaces/open (the Open folder
//     dialog), kept for the life of the process.
//
// The id is derived from the folder's real path (symlinks resolved), so a link
// to a folder names the folder it points at and gets no access of its own.
// An unknown, malformed or unreachable id is refused with the same generic
// error whatever the reason.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/SniksaX/Konsolai/internal/store"
)

// workspaceID is the opaque id of a folder: "w" and 16 hex digits of the hash
// of its real path. It reveals nothing and grants nothing by itself: only an id
// that matches a project the server knows resolves to a folder.
func workspaceID(path string) string {
	real := filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(real); err == nil {
		real = filepath.Clean(resolved)
	}
	sum := sha256.Sum256([]byte(real))
	return "w" + hex.EncodeToString(sum[:8])
}

// openedWorkspaces are the folders opened in this process, by real path.
type openedWorkspaces struct {
	paths map[string]struct{}
}

// invalidProject is the one refusal of the project routes.
func invalidProject() *fsPathError {
	return &fsPathError{status: http.StatusBadRequest, code: "bad_request", text: "invalid path"}
}

// knownWorkspaces lists the folders the server knows as projects.
func (s *Server) knownWorkspaces(ctx context.Context) []string {
	current := s.workspaceCurrent()
	known := []string{current}
	if s.opts.Sessions != nil {
		if rows, err := s.opts.Sessions.SessionsOfKind(ctx, s.opts.Profile, store.KindCode, current, workspaceSessionCap); err == nil {
			for _, row := range rows {
				if strings.TrimSpace(row.CWD) != "" {
					known = append(known, filepath.Clean(row.CWD))
				}
			}
		}
	}
	s.openedMu.Lock()
	defer s.openedMu.Unlock()
	for path := range s.opened.paths {
		// An opened folder stays a project only while it is still the folder
		// that was opened: one swapped for a link to somewhere else is not.
		if resolved, err := filepath.EvalSymlinks(path); err == nil && filepath.Clean(resolved) == path {
			known = append(known, path)
		}
	}
	return known
}

// resolveProject maps a project id to its folder: a known project that still
// passes the Open folder check, or the generic refusal.
func (s *Server) resolveProject(ctx context.Context, id string) (string, *fsPathError) {
	id = strings.TrimSpace(id)
	if id == "" || len(id) > 32 {
		return "", invalidProject()
	}
	for _, path := range s.knownWorkspaces(ctx) {
		if workspaceID(path) != id {
			continue
		}
		root, err := s.resolveWorkspacePath(path)
		if err != nil {
			return "", invalidProject()
		}
		return root, nil
	}
	return "", invalidProject()
}

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/workspaces/open", s.openWorkspaceHTTP)
		mux.HandleFunc("/api/workspaces/open", fsMethodNotAllowed)
	})
}

// openWorkspaceHTTP answers POST /api/workspaces/open {path}: the folder the
// user picked in Open folder becomes a project. It passes the same check as
// GET /api/fs/workspace and answers {id, path, name}.
func (s *Server) openWorkspaceHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := decodeProjectPrefsBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid request")
		return
	}
	root, pathErr := s.resolveWorkspacePath(body.Path)
	if pathErr != nil {
		pathErr.write(w)
		return
	}
	s.openedMu.Lock()
	if s.opened.paths == nil {
		s.opened.paths = map[string]struct{}{}
	}
	s.opened.paths[root] = struct{}{}
	s.openedMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"id": workspaceID(root), "path": root, "name": filepath.Base(root)})
}
