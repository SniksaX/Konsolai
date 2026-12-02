package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// F4 sidebar project layout: the page's per-profile project preferences. The
// routes are registered through the package-level extraRoutes seam from this
// feature file, so Server.routes stays untouched, and they sit behind the same
// token/cookie, Host/Origin and CSP middleware as every other route. They are
// human-only: no model tool reads or writes them, and no handler renames, moves
// or deletes a folder on disk — path is a display key only.
//
// The session service exposes the optional session.ProjectPrefsService
// extension; a server without it (or without a session service) answers the
// same documented 501 as the other history routes.
func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		s.registerProjectPrefsRoutes(mux)
	})
}

// projectPrefsBody is the parsed PUT /api/project-prefs body. Parent needs the
// raw JSON so absent means "keep the stored parent" while an explicit null or
// "" clears it.
type projectPrefsBody struct {
	Path   string          `json:"path"`
	Label  *string         `json:"label"`
	Hidden *bool           `json:"hidden"`
	Parent json.RawMessage `json:"parent"`
}

// projectPrefsOrderBody is the parsed PUT /api/project-prefs/order body.
type projectPrefsOrderBody struct {
	Paths []string `json:"paths"`
}

// projectPrefJSON is one row as the page reads it. The stored profile and
// updated_at stay server-side; the page gets the display fields only.
type projectPrefJSON struct {
	Path     string `json:"path"`
	Label    string `json:"label"`
	Hidden   bool   `json:"hidden"`
	Position int    `json:"position"`
	Parent   string `json:"parent"`
}

// projectPrefsListBody is the documented list answer, shared by GET, PUT and the
// order route (the order route returns the full list after assigning positions).
func projectPrefsListBody(profile string, rows []store.ProjectPref) map[string]any {
	projects := make([]projectPrefJSON, 0, len(rows))
	for _, row := range rows {
		projects = append(projects, projectPrefJSON{
			Path: row.Path, Label: row.Label, Hidden: row.Hidden,
			Position: row.Position, Parent: row.Parent,
		})
	}
	return map[string]any{"profile": profile, "projects": projects}
}

// projectPrefsRowJSON returns one stored row as the page reads it.
func projectPrefsRowJSON(row store.ProjectPref) projectPrefJSON {
	return projectPrefJSON{
		Path: row.Path, Label: row.Label, Hidden: row.Hidden,
		Position: row.Position, Parent: row.Parent,
	}
}

// registerProjectPrefsRoutes mounts the three F4 routes.
func (s *Server) registerProjectPrefsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/project-prefs", s.getProjectPrefs)
	mux.HandleFunc("PUT /api/project-prefs", s.putProjectPref)
	mux.HandleFunc("PUT /api/project-prefs/order", s.putProjectPrefOrder)
}

// projectPrefsService resolves the optional session extension, or false when
// the adapter does not offer it (documented 501).
func (s *Server) projectPrefsService() (session.ProjectPrefsService, bool) {
	if s == nil || s.opts.Sessions == nil {
		return nil, false
	}
	svc, ok := s.opts.Sessions.(session.ProjectPrefsService)
	return svc, ok
}

// decodeProjectPrefsBody decodes one strict JSON body: unknown fields and any
// second JSON value are refused, and the shared 1 MiB request cap applies.
func decodeProjectPrefsBody(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("multiple JSON values")
	}
	return nil
}

// getProjectPrefs answers GET /api/project-prefs: only the configured profile's
// rows, ordered by position then path.
func (s *Server) getProjectPrefs(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.projectPrefsService()
	if !ok {
		writeError(w, http.StatusNotImplemented, "internal", historyNotWired)
		return
	}
	rows, err := svc.ProjectPrefs(r.Context(), s.opts.Profile)
	if err != nil {
		s.logHistoryError("project prefs list", err)
		writeError(w, http.StatusInternalServerError, "internal", "could not load project prefs")
		return
	}
	writeJSON(w, http.StatusOK, projectPrefsListBody(s.opts.Profile, rows))
}

// putProjectPref answers PUT /api/project-prefs: one upsert, returning the row.
func (s *Server) putProjectPref(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.projectPrefsService()
	if !ok {
		writeError(w, http.StatusNotImplemented, "internal", historyNotWired)
		return
	}
	var body projectPrefsBody
	if err := decodeProjectPrefsBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid project request")
		return
	}
	update := session.ProjectPrefUpdate{Path: body.Path, Label: body.Label, Hidden: body.Hidden}
	if len(body.Parent) > 0 {
		parent, err := projectPrefParent(body.Parent)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "invalid project request")
			return
		}
		update.Parent = &parent
	}
	row, err := svc.UpsertProjectPref(r.Context(), s.opts.Profile, update)
	switch {
	case errors.Is(err, session.ErrInvalidProjectParent):
		writeError(w, http.StatusBadRequest, "bad_request", "invalid project parent")
		return
	case errors.Is(err, session.ErrInvalidProjectRequest):
		writeError(w, http.StatusBadRequest, "bad_request", "invalid project request")
		return
	case err != nil:
		s.logHistoryError("project prefs save", err)
		writeError(w, http.StatusInternalServerError, "internal", "could not save project prefs")
		return
	}
	writeJSON(w, http.StatusOK, projectPrefsRowJSON(row))
}

// projectPrefParent parses the raw parent value: null and "" both clear the
// parent, a string is kept for the session layer to validate.
func projectPrefParent(raw json.RawMessage) (string, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", nil
	}
	var parent string
	if err := json.Unmarshal(raw, &parent); err != nil {
		return "", err
	}
	return parent, nil
}

// putProjectPrefOrder answers PUT /api/project-prefs/order: positions 0..n-1 in
// the given order, then the full list.
func (s *Server) putProjectPrefOrder(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.projectPrefsService()
	if !ok {
		writeError(w, http.StatusNotImplemented, "internal", historyNotWired)
		return
	}
	var body projectPrefsOrderBody
	if err := decodeProjectPrefsBody(r, &body); err != nil || body.Paths == nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid project order")
		return
	}
	rows, err := svc.ReorderProjectPrefs(r.Context(), s.opts.Profile, body.Paths)
	switch {
	case errors.Is(err, session.ErrInvalidProjectOrder):
		writeError(w, http.StatusBadRequest, "bad_request", "invalid project order")
		return
	case err != nil:
		s.logHistoryError("project prefs order", err)
		writeError(w, http.StatusInternalServerError, "internal", "could not save project prefs")
		return
	}
	writeJSON(w, http.StatusOK, projectPrefsListBody(s.opts.Profile, rows))
}
