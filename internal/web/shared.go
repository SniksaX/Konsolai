package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// sharedBodyBytes limits one upload of shared files.
const sharedBodyBytes = store.MaxSharedBytes + maxBodyBytes

// projectSessionCap is how many sessions the detail of a project lists.
const projectSessionCap = 200

type sharedProjectJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Named is false for a folder that nobody gave a name.
	Named       bool     `json:"named"`
	Folder      string   `json:"folder"`
	Rules       string   `json:"rules"`
	RemoteHosts []string `json:"remote_hosts"`
	Sessions    int      `json:"sessions"`
	Files       int      `json:"files"`
	Bytes       int64    `json:"bytes"`
	UpdatedAt   string   `json:"updated_at"`
}

type sharedFileJSON struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Size      int    `json:"size"`
	UpdatedAt string `json:"updated_at"`
}

func newSharedProject(p store.SharedProject) sharedProjectJSON {
	return sharedProjectJSON{ID: p.ID, Name: p.Title, Named: p.Name != "", Folder: p.Folder, Rules: p.Rules,
		RemoteHosts: append([]string{}, p.RemoteHosts...), Sessions: p.Sessions, Files: p.Files, Bytes: p.Bytes,
		UpdatedAt: p.UpdatedAt.UTC().Format(time.RFC3339)}
}

func newSharedFile(f store.SharedFile) sharedFileJSON {
	return sharedFileJSON{ID: f.ID, Name: f.Name, Kind: f.Kind, Size: f.Size, UpdatedAt: f.UpdatedAt.UTC().Format(time.RFC3339)}
}

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/projects", s.sharedRoute(s.listShared))
		mux.HandleFunc("POST /api/projects", s.sharedRoute(s.createShared))
		mux.HandleFunc("/api/projects", fileMethodNotAllowed)
		mux.HandleFunc("GET /api/projects/{project}", s.sharedRoute(s.showShared))
		mux.HandleFunc("PATCH /api/projects/{project}", s.sharedRoute(s.changeShared))
		mux.HandleFunc("DELETE /api/projects/{project}", s.sharedRoute(s.deleteShared))
		mux.HandleFunc("/api/projects/{project}", fileMethodNotAllowed)
		mux.HandleFunc("POST /api/projects/{project}/files", s.sharedRoute(s.addSharedFiles))
		mux.HandleFunc("/api/projects/{project}/files", fileMethodNotAllowed)
		mux.HandleFunc("GET /api/projects/{project}/files/{file}", s.sharedRoute(s.sharedFile))
		mux.HandleFunc("DELETE /api/projects/{project}/files/{file}", s.sharedRoute(s.deleteSharedFile))
		mux.HandleFunc("/api/projects/{project}/files/{file}", fileMethodNotAllowed)
		mux.HandleFunc("PUT /api/sessions/{id}/project", s.sharedRoute(s.moveSession))
		mux.HandleFunc("/api/sessions/{id}/project", fileMethodNotAllowed)
	})
}

var sharedUploadPath = regexp.MustCompile(`^/api/projects/[0-9]+/files$`)

// isSharedUpload reports an upload of shared files, which has a limit of its own.
func isSharedUpload(r *http.Request) bool {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && kind == "multipart/form-data" && r.Method == http.MethodPost && sharedUploadPath.MatchString(r.URL.Path)
}

// sharedRoute gives a handler the projects and turns its error into the answer.
func (s *Server) sharedRoute(do func(session.ProjectsService, http.ResponseWriter, *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		svc, err := session.Projects(s.opts.Sessions)
		if err != nil {
			writeError(w, http.StatusNotImplemented, "no_database", session.ProjectErrorText(err))
			return
		}
		if err := do(svc, w, r); err != nil {
			s.writeSharedError(w, err)
		}
	}
}

var errSharedRequest = errors.New("invalid project request")

func (s *Server) writeSharedError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	text := session.ProjectErrorText(err)
	switch {
	case errors.Is(err, errSharedRequest):
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
	case errors.As(err, &tooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "bad_request", session.ProjectErrorText(store.ErrSharedFull))
	case errors.Is(err, store.ErrNoSharedProject), errors.Is(err, store.ErrNoSharedFile), errors.Is(err, store.ErrSessionNotFound):
		writeError(w, http.StatusNotFound, "not_found", text)
	case errors.Is(err, store.ErrSharedNameTaken), errors.Is(err, store.ErrSharedFolderTaken):
		writeError(w, http.StatusConflict, "conflict", text)
	case errors.Is(err, session.ErrSharedSize), errors.Is(err, pictures.ErrSize), errors.Is(err, store.ErrSharedFull):
		writeError(w, http.StatusRequestEntityTooLarge, "bad_request", text)
	case text != "":
		writeError(w, http.StatusBadRequest, "bad_request", text)
	default:
		s.logHistoryError("projects", err)
		writeError(w, http.StatusInternalServerError, "internal", "could not read or change the project")
	}
}

// sharedOf reads the project of the path. One of another profile is not there.
func (s *Server) sharedOf(svc session.ProjectsService, r *http.Request) (store.SharedProject, error) {
	id, err := strconv.ParseInt(r.PathValue("project"), 10, 64)
	if err != nil {
		return store.SharedProject{}, store.ErrNoSharedProject
	}
	return svc.SharedProject(r.Context(), s.opts.Profile, id)
}

func sharedFileID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("file"), 10, 64)
	if err != nil {
		return 0, store.ErrNoSharedFile
	}
	return id, nil
}

func (s *Server) listShared(svc session.ProjectsService, w http.ResponseWriter, r *http.Request) error {
	list, err := svc.SharedProjects(r.Context(), s.opts.Profile)
	if err != nil {
		return err
	}
	out := []sharedProjectJSON{}
	for _, p := range list {
		out = append(out, newSharedProject(p))
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": out})
	return nil
}

type sharedProjectBody struct {
	Name   *string `json:"name"`
	Folder *string `json:"folder"`
	Rules  *string `json:"rules"`
}

// readSharedBody reads the fields of a project. A folder has to be one that a
// session may work in.
func (s *Server) readSharedBody(w http.ResponseWriter, r *http.Request) (c store.SharedProjectChange, ok bool) {
	var body sharedProjectBody
	if decodeProjectPrefsBody(r, &body) != nil {
		s.writeSharedError(w, errSharedRequest)
		return c, false
	}
	if body.Folder != nil && *body.Folder != "" {
		folder, pathErr := s.resolveWorkspacePath(*body.Folder)
		if pathErr != nil {
			pathErr.write(w)
			return c, false
		}
		body.Folder = &folder
	}
	return store.SharedProjectChange{Name: body.Name, Folder: body.Folder, Rules: body.Rules}, true
}

func (s *Server) createShared(svc session.ProjectsService, w http.ResponseWriter, r *http.Request) error {
	c, ok := s.readSharedBody(w, r)
	if !ok {
		return nil
	}
	if c.Name == nil {
		return session.ErrProjectName
	}
	if c.Rules != nil && len([]rune(*c.Rules)) > session.MaxRules {
		return session.ErrProjectRules // before anything is made
	}
	folder := ""
	if c.Folder != nil {
		folder = *c.Folder
	}
	p, err := svc.CreateSharedProject(r.Context(), s.opts.Profile, *c.Name, folder)
	if err == nil && c.Rules != nil {
		p, err = svc.UpdateSharedProject(r.Context(), s.opts.Profile, p.ID, store.SharedProjectChange{Rules: c.Rules})
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, newSharedProject(p))
	return nil
}

func (s *Server) showShared(svc session.ProjectsService, w http.ResponseWriter, r *http.Request) error {
	p, err := s.sharedOf(svc, r)
	if err != nil {
		return err
	}
	files, err := svc.SharedFiles(r.Context(), p.ID)
	if err != nil {
		return err
	}
	rows, err := svc.SharedProjectSessions(r.Context(), s.opts.Profile, p.ID, projectSessionCap)
	if err != nil {
		return err
	}
	list, sessions := []sharedFileJSON{}, []sessionRow{}
	for _, f := range files {
		list = append(list, newSharedFile(f))
	}
	for _, row := range rows {
		one := newSessionRow(row)
		one.ProjectID = p.ID
		sessions = append(sessions, one)
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": newSharedProject(p), "files": list, "sessions": sessions})
	return nil
}

func (s *Server) changeShared(svc session.ProjectsService, w http.ResponseWriter, r *http.Request) error {
	p, err := s.sharedOf(svc, r)
	if err != nil {
		return err
	}
	c, ok := s.readSharedBody(w, r)
	if !ok {
		return nil
	}
	if p, err = svc.UpdateSharedProject(r.Context(), s.opts.Profile, p.ID, c); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, newSharedProject(p))
	return nil
}

func (s *Server) deleteShared(svc session.ProjectsService, w http.ResponseWriter, r *http.Request) error {
	p, err := s.sharedOf(svc, r)
	if err == nil {
		err = svc.DeleteSharedProject(r.Context(), s.opts.Profile, p.ID)
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
	return nil
}

// addSharedFiles stores every part "file" of a form. One that cannot be shared
// does not stop the others.
func (s *Server) addSharedFiles(svc session.ProjectsService, w http.ResponseWriter, r *http.Request) error {
	p, err := s.sharedOf(svc, r)
	if err != nil {
		_, _ = io.Copy(io.Discard, r.Body) // a browser reads the answer only after it could send everything
		return err
	}
	form, err := r.MultipartReader()
	if err != nil {
		return errSharedRequest
	}
	type refused struct {
		Name    string `json:"name"`
		Message string `json:"message"`
	}
	saved, errs := []sharedFileJSON{}, []refused{}
	var last error
	for {
		part, err := form.NextPart()
		if err == io.EOF {
			break
		}
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return err
		}
		if err != nil || part.FormName() != "file" {
			return errSharedRequest
		}
		data, err := io.ReadAll(io.LimitReader(part, pictures.MaxBytes+1))
		if errors.As(err, &tooLarge) {
			return err
		}
		if err != nil {
			return errSharedRequest
		}
		f, err := svc.SaveSharedFile(r.Context(), p.ID, part.FileName(), data)
		if err == nil {
			saved = append(saved, newSharedFile(f))
			continue
		}
		text := session.ProjectErrorText(err)
		if text == "" {
			return err
		}
		last = err
		errs = append(errs, refused{Name: part.FileName(), Message: text})
	}
	if len(saved) == 0 {
		if last == nil {
			last = errSharedRequest
		}
		return last
	}
	writeJSON(w, http.StatusCreated, map[string]any{"files": saved, "refused": errs})
	return nil
}

// sharedFile answers with the file itself. The browser never runs it: text is
// always plain.
func (s *Server) sharedFile(svc session.ProjectsService, w http.ResponseWriter, r *http.Request) error {
	p, err := s.sharedOf(svc, r)
	if err != nil {
		return err
	}
	id, err := sharedFileID(r)
	if err != nil {
		return err
	}
	f, err := svc.SharedFile(r.Context(), p.ID, id)
	if err != nil {
		return err
	}
	kind := "text/plain; charset=utf-8"
	if f.Kind == store.SharedPicture {
		if kind = pictures.TypeOf(f.Content); kind == "" {
			return store.ErrNoSharedFile
		}
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Disposition", "inline; filename*=UTF-8''"+url.PathEscape(f.Name))
	h.Set("Cache-Control", "private, no-cache")
	_, _ = w.Write(f.Content)
	return nil
}

func (s *Server) deleteSharedFile(svc session.ProjectsService, w http.ResponseWriter, r *http.Request) error {
	p, err := s.sharedOf(svc, r)
	if err != nil {
		return err
	}
	id, err := sharedFileID(r)
	if err == nil {
		err = svc.DeleteSharedFile(r.Context(), p.ID, id)
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
	return nil
}

// moveSession puts a session into a project, or takes it out with null.
func (s *Server) moveSession(svc session.ProjectsService, w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Project json.RawMessage `json:"project"`
	}
	var id *int64
	if decodeProjectPrefsBody(r, &body) != nil || len(body.Project) == 0 || json.Unmarshal(body.Project, &id) != nil {
		return errSharedRequest
	}
	session := r.PathValue("id")
	if err := svc.SetSessionSharedProject(r.Context(), s.opts.Profile, session, id); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"session_id": session, "project": s.projectOfSession(r.Context(), session)})
	return nil
}

// projectOfSession is the project as the detail of a session names it, or nil.
func (s *Server) projectOfSession(ctx context.Context, id string) any {
	svc, err := session.Projects(s.opts.Sessions)
	if err != nil {
		return nil
	}
	p, ok, err := svc.SessionSharedProject(ctx, id)
	if err != nil {
		s.logHistoryError("project of a session", err)
	}
	if err != nil || !ok {
		return nil
	}
	return map[string]any{"id": p.ID, "name": p.Title, "named": p.Name != ""}
}

// addProjects writes the project of each session into its row.
func (s *Server) addProjects(ctx context.Context, lists ...[]sessionRow) {
	svc, err := session.Projects(s.opts.Sessions)
	if err != nil {
		return
	}
	var ids []string
	for _, rows := range lists {
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	of, err := svc.SharedProjectsOfSessions(ctx, s.opts.Profile, ids)
	if err != nil {
		s.logHistoryError("projects of sessions", err)
		return
	}
	for _, rows := range lists {
		for i := range rows {
			rows[i].ProjectID = of[rows[i].ID]
		}
	}
}

// startProject checks the project of a new session. Its folder is the workspace
// when the request names none.
func (s *Server) startProject(w http.ResponseWriter, r *http.Request, req *TurnRequest) bool {
	if req.Project == 0 {
		return true
	}
	if req.SessionID != "" {
		writeError(w, http.StatusBadRequest, "bad_request", "project is only for a new session")
		return false
	}
	svc, err := session.Projects(s.opts.Sessions)
	if err != nil {
		writeError(w, http.StatusNotImplemented, "no_database", session.ProjectErrorText(err))
		return false
	}
	p, err := svc.SharedProject(r.Context(), s.opts.Profile, req.Project)
	if err != nil {
		s.writeSharedError(w, err)
		return false
	}
	if req.Kind != store.KindChat && strings.TrimSpace(req.Workspace) == "" {
		req.Workspace = p.Folder
	}
	return true
}
