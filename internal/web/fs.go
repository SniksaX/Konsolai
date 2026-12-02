package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/config"
	"golang.org/x/sys/unix"
)

// The file browser: GET /api/fs/list browses any directory the server process
// can read (the root included) names-only, GET /api/fs/workspace says whether a
// folder may be opened as a workspace, and POST /api/fs/mkdir creates one plain
// directory. All routes are human-only: no model tool exposes them and they sit
// behind the cookie/Host/Origin/CSP middleware. Every target path is
// symlink-resolved. The sensitive read denylist is refused for the directory
// itself and everything below it, including the Konsolai secrets directory and
// every profile safety.extra_read_deny prefix (the same list the file tools
// read). Writes (mkdir, turn workspaces) are the conservative half: a workspace
// must additionally stay out of the system roots and be writable.
const (
	fsMaxEntries = 1000
	fsMaxNameLen = 64

	// fsWorkspaceSystemMessage and fsWorkspaceSensitiveMessage are the plain,
	// path-free reasons GET /api/fs/workspace and a turn workspace carry. They
	// name the cause in words, never a path list or internals.
	fsWorkspaceSystemMessage    = "That folder is a system location; the agent could not safely write there. Pick a folder under your home or a project directory."
	fsWorkspaceSensitiveMessage = "That folder is protected: it holds credentials or private data, so the agent cannot use it as a workspace."
)

// fsSystemWorkspaceRoots can never be opened as a workspace, neither the roots
// themselves nor anything below them. The filesystem root is handled exactly:
// every path is below it, so refusing its descendants would refuse every
// folder; the root itself is refused.
var fsSystemWorkspaceRoots = []string{
	"/etc", "/usr", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/boot",
	"/dev", "/proc", "/sys", "/run", "/var", "/root", "/opt", "/srv",
}

// fsRefusedHomeDirs are directories below $HOME that are never listed, walked
// into or created in: keys, cloud credentials, browser profiles, the SSH/GPG
// state and the Konsolai secrets directory (added dynamically from
// config.SecretPath).
var fsRefusedHomeDirs = []string{
	".ssh",
	".gnupg",
	".aws",
	".azure",
	".kube",
	".docker",
	".password-store",
	filepath.Join(".local", "share", "keyrings"),
	".mozilla",
	filepath.Join(".config", "google-chrome"),
	filepath.Join(".config", "chromium"),
	filepath.Join(".config", "BraveSoftware"),
	filepath.Join(".config", "konsolai"),
}

// fsEntryJSON is one directory name in a listing. Names and paths only: no
// sizes, contents or metadata cross the API.
type fsEntryJSON struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// fsListingJSON is one GET /api/fs/list answer.
type fsListingJSON struct {
	Path      string        `json:"path"`
	Entries   []fsEntryJSON `json:"entries"`
	Truncated bool          `json:"truncated,omitempty"`
}

// fsScope is the resolved confinement of one request: the roots a path may
// live under, and the prefixes that are refused outright.
type fsScope struct {
	roots []string
	deny  []string
}

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		s.registerFSRoutes(mux)
	})
}

// registerFSRoutes mounts the R5 file-browser routes. They are method specific
// so a wrong method never reaches a handler; the fallbacks answer the standard
// JSON error instead of the mux's text 405.
func (s *Server) registerFSRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/fs/list", s.fsListHTTP)
	mux.HandleFunc("GET /api/fs/workspace", s.fsWorkspaceHTTP)
	mux.HandleFunc("POST /api/fs/mkdir", s.fsMkdirHTTP)
	mux.HandleFunc("/api/fs/list", fsMethodNotAllowed)
	mux.HandleFunc("/api/fs/workspace", fsMethodNotAllowed)
	mux.HandleFunc("/api/fs/mkdir", fsMethodNotAllowed)
}

// fsMethodNotAllowed answers a wrong method with the standard JSON error.
func fsMethodNotAllowed(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
}

// fsListHTTP answers GET /api/fs/list?path=<abs>&hidden=0|1.
func (s *Server) fsListHTTP(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	rawPath := strings.TrimSpace(query.Get("path"))
	hidden, ok := fsParseHidden(query.Get("hidden"))
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid hidden flag")
		return
	}
	scope, err := s.fsScope()
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "home directory is not available")
		return
	}
	target := rawPath
	if target == "" {
		target = scope.roots[0]
	}
	resolved, pathErr := scope.resolveListingPath(target)
	if pathErr != nil {
		pathErr.write(w)
		return
	}
	entries, err := os.ReadDir(resolved)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "could not read directory")
		return
	}
	out := make([]fsEntryJSON, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !hidden && strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(resolved, name)
		isDir := entry.IsDir()
		if !isDir && entry.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(full); err == nil && st.IsDir() {
				isDir = true
			}
		}
		if !isDir {
			continue
		}
		out = append(out, fsEntryJSON{Name: name, Path: full})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	truncated := false
	if len(out) > fsMaxEntries {
		out = out[:fsMaxEntries]
		truncated = true
	}
	writeJSON(w, http.StatusOK, fsListingJSON{Path: resolved, Entries: out, Truncated: truncated})
}

// fsParseHidden accepts the documented 0/1 switch; an absent value is 0.
func fsParseHidden(raw string) (bool, bool) {
	switch strings.TrimSpace(raw) {
	case "", "0":
		return false, true
	case "1":
		return true, true
	default:
		return false, false
	}
}

// fsWorkspaceHTTP answers GET /api/fs/workspace?path=<abs>: whether the folder
// may be OPENED as a workspace. It is read-only; the refusal names the reason in
// plain words and never a path.
func (s *Server) fsWorkspaceHTTP(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("path"))
	if raw == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid path")
		return
	}
	resolved, pathErr := s.resolveWorkspacePath(raw)
	if pathErr != nil {
		pathErr.write(w)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": resolved, "allowed": true})
}

// fsMkdirRequest is one POST /api/fs/mkdir body.
type fsMkdirRequest struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// fsMkdirHTTP answers POST /api/fs/mkdir {path,name}. The name is one plain
// segment, the parent is confined and refused like a listing, nothing is ever
// overwritten, and only the operation outcome is logged (never a path).
func (s *Server) fsMkdirHTTP(w http.ResponseWriter, r *http.Request) {
	var req fsMkdirRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1))
	if err := dec.Decode(&req); err != nil {
		s.logFSMkdir("invalid")
		writeError(w, http.StatusBadRequest, "bad_request", "invalid request")
		return
	}
	parent := strings.TrimSpace(req.Path)
	if parent == "" || !fsValidName(req.Name) {
		s.logFSMkdir("invalid")
		writeError(w, http.StatusBadRequest, "bad_request", "invalid name")
		return
	}
	scope, err := s.fsScope()
	if err != nil {
		s.logFSMkdir("invalid")
		writeError(w, http.StatusBadRequest, "bad_request", "home directory is not available")
		return
	}
	resolved, pathErr := scope.resolvePathInScope(parent)
	if pathErr != nil {
		if pathErr.status == http.StatusForbidden {
			s.logFSMkdir("refused")
		} else {
			s.logFSMkdir("invalid")
		}
		pathErr.write(w)
		return
	}
	target := filepath.Join(resolved, req.Name)
	if !scope.inside(target) || scope.refused(target) {
		s.logFSMkdir("refused")
		writeError(w, http.StatusForbidden, "forbidden", "path is not allowed")
		return
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		switch {
		case errors.Is(err, os.ErrExist):
			s.logFSMkdir("exists")
			writeError(w, http.StatusConflict, "bad_request", "already exists")
		case errors.Is(err, os.ErrNotExist):
			s.logFSMkdir("invalid")
			writeError(w, http.StatusBadRequest, "bad_request", "invalid path")
		case errors.Is(err, os.ErrPermission):
			s.logFSMkdir("refused")
			writeError(w, http.StatusForbidden, "forbidden", "path is not allowed")
		default:
			s.logFSMkdir("failed")
			writeError(w, http.StatusBadRequest, "bad_request", "could not create directory")
		}
		return
	}
	s.logFSMkdir("created")
	writeJSON(w, http.StatusCreated, map[string]any{"path": target})
}

// fsValidName reports whether name is one plain directory segment: 1..64
// runes, no separators, no control characters, not "." or "..", and no
// leading/trailing whitespace.
func fsValidName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if name != strings.TrimSpace(name) {
		return false
	}
	if utf8.RuneCountInString(name) > fsMaxNameLen {
		return false
	}
	for _, r := range name {
		if r == '/' || r == '\\' || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// fsScope builds the confinement for one request: the resolved $HOME and /tmp
// roots plus the refused prefixes of the configured profile.
func (s *Server) fsScope() (*fsScope, error) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return nil, errors.New("web: home directory is not available")
	}
	cleanHome := filepath.Clean(home)
	realHome, err := filepath.EvalSymlinks(cleanHome)
	if err != nil {
		return nil, fmt.Errorf("web: home directory: %w", err)
	}
	scope := &fsScope{roots: []string{realHome}}
	if realTmp, err := filepath.EvalSymlinks("/tmp"); err == nil {
		scope.roots = append(scope.roots, filepath.Clean(realTmp))
	}
	for _, sub := range fsRefusedHomeDirs {
		scope.deny = append(scope.deny, filepath.Join(realHome, sub))
	}
	if secrets, err := config.SecretPath(); err == nil {
		scope.deny = append(scope.deny, fsResolveUnderHome(filepath.Dir(secrets), cleanHome, realHome))
	}
	for _, raw := range s.browserProfile().Safety.ExtraReadDeny {
		if resolved := fsResolveUnderHome(raw, cleanHome, realHome); resolved != "" {
			scope.deny = append(scope.deny, resolved)
		}
	}
	return scope, nil
}

// fsResolveUnderHome maps one hostile-or-config path to a comparable absolute
// path: "~" expands to the user's home, an unresolved HOME prefix maps onto the
// resolved one, and an existing path is symlink-resolved. Unusable input is "".
func fsResolveUnderHome(raw, cleanHome, realHome string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	switch {
	case p == "~":
		p = realHome
	case strings.HasPrefix(p, "~/"):
		p = filepath.Join(realHome, strings.TrimPrefix(p, "~/"))
	}
	p = filepath.Clean(p)
	if !filepath.IsAbs(p) {
		return ""
	}
	if p == cleanHome {
		p = realHome
	} else if strings.HasPrefix(p, cleanHome+string(filepath.Separator)) {
		p = filepath.Join(realHome, strings.TrimPrefix(p, cleanHome+string(filepath.Separator)))
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(real)
	}
	return p
}

// browserProfile returns the process profile the file browser policy reads: the
// entry's command Env carries the loaded profile, and a bare embedder falls back
// to resolving this server's profile name from the configured file.
func (s *Server) browserProfile() config.Profile {
	if s != nil && s.opts.Commands != nil && s.opts.Commands.Env != nil {
		if env := s.opts.Commands.Env(context.Background()); env != nil && env.Profile.Name != "" {
			return env.Profile
		}
	}
	if file, err := config.Load(config.ResolveConfigPath("")); err == nil {
		if profile, err := file.Resolve(s.opts.Profile); err == nil {
			return profile
		}
	}
	return config.Builtin()
}

// fsPathError is one directory-validation failure with the contract status.
type fsPathError struct {
	status int
	code   string
	text   string
}

// write answers the failure.
func (e *fsPathError) write(w http.ResponseWriter) {
	writeError(w, e.status, e.code, e.text)
}

// resolvePathInScope validates one directory against the confinement: absolute,
// existing, symlink-resolved, inside $HOME or /tmp, not a refused prefix and a
// directory.
func (sc *fsScope) resolvePathInScope(raw string) (string, *fsPathError) {
	path := strings.TrimSpace(raw)
	if path == "" || !filepath.IsAbs(path) {
		return "", &fsPathError{status: http.StatusBadRequest, code: "bad_request", text: "invalid path"}
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return "", &fsPathError{status: http.StatusBadRequest, code: "bad_request", text: "invalid path"}
	}
	resolved = filepath.Clean(resolved)
	if !sc.inside(resolved) || sc.refused(resolved) {
		return "", &fsPathError{status: http.StatusForbidden, code: "forbidden", text: "path is not allowed"}
	}
	st, err := os.Stat(resolved)
	if err != nil {
		return "", &fsPathError{status: http.StatusBadRequest, code: "bad_request", text: "invalid path"}
	}
	if !st.IsDir() {
		return "", &fsPathError{status: http.StatusBadRequest, code: "bad_request", text: "path is not a directory"}
	}
	return resolved, nil
}

// resolveListingPath validates one GET /api/fs/list target: absolute, existing,
// symlink-resolved, not a sensitive prefix, and a directory. Unlike the write
// confinement it needs no root, so any directory the process can read is
// browsable (the filesystem root included).
func (sc *fsScope) resolveListingPath(raw string) (string, *fsPathError) {
	path := strings.TrimSpace(raw)
	if path == "" || !filepath.IsAbs(path) {
		return "", &fsPathError{status: http.StatusBadRequest, code: "bad_request", text: "invalid path"}
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return "", &fsPathError{status: http.StatusBadRequest, code: "bad_request", text: "invalid path"}
	}
	resolved = filepath.Clean(resolved)
	if sc.refused(resolved) {
		return "", &fsPathError{status: http.StatusForbidden, code: "forbidden", text: "path is not allowed"}
	}
	st, err := os.Stat(resolved)
	if err != nil {
		return "", &fsPathError{status: http.StatusBadRequest, code: "bad_request", text: "invalid path"}
	}
	if !st.IsDir() {
		return "", &fsPathError{status: http.StatusBadRequest, code: "bad_request", text: "path is not a directory"}
	}
	return resolved, nil
}

// resolveWorkspacePath validates a folder the page wants to OPEN as a workspace
// (GET /api/fs/workspace) and the POST /api/turns "workspace" body. A workspace
// must be an existing, symlink-resolved, writable directory that is not a
// sensitive tree and not a system root or below one. The refusal carries the
// plain reason (404-style internals never leak); an unusable path is a 400
// "invalid path".
func (s *Server) resolveWorkspacePath(raw string) (string, *fsPathError) {
	invalid := &fsPathError{status: http.StatusBadRequest, code: "bad_request", text: "invalid path"}
	scope, err := s.fsScope()
	if err != nil {
		return "", invalid
	}
	path := strings.TrimSpace(raw)
	if path == "" || !filepath.IsAbs(path) {
		return "", invalid
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return "", invalid
	}
	resolved = filepath.Clean(resolved)
	if scope.refused(resolved) {
		return "", &fsPathError{status: http.StatusForbidden, code: "forbidden", text: fsWorkspaceSensitiveMessage}
	}
	if fsWorkspaceSystemPath(resolved) {
		return "", &fsPathError{status: http.StatusForbidden, code: "forbidden", text: fsWorkspaceSystemMessage}
	}
	st, err := os.Stat(resolved)
	if err != nil || !st.IsDir() {
		return "", invalid
	}
	// An unreadable or read-only folder cannot be a workspace: the agent could
	// not write there. Access is checked as the server process's identity.
	if err := unix.Access(resolved, unix.W_OK); err != nil {
		return "", invalid
	}
	return resolved, nil
}

// fsWorkspaceSystemPath reports whether p is a system root or below one. The
// filesystem root is refused exactly: every path is below it, so refusing its
// descendants would refuse every folder.
func fsWorkspaceSystemPath(p string) bool {
	p = filepath.Clean(p)
	if p == string(filepath.Separator) {
		return true
	}
	for _, root := range fsSystemWorkspaceRoots {
		if fsContains(root, p) {
			return true
		}
	}
	return false
}

// inside reports whether p is one of the allowed roots or below it.
func (sc *fsScope) inside(p string) bool {
	for _, root := range sc.roots {
		if fsContains(root, p) {
			return true
		}
	}
	return false
}

// refused reports whether p is a refused prefix or below one.
func (sc *fsScope) refused(p string) bool {
	for _, deny := range sc.deny {
		if deny != "" && fsContains(deny, p) {
			return true
		}
	}
	return false
}

// fsContains reports whether p is root or inside it.
func fsContains(root, p string) bool {
	root = filepath.Clean(root)
	p = filepath.Clean(p)
	if root == "" || p == "" {
		return false
	}
	if p == root {
		return true
	}
	return strings.HasPrefix(p, root+string(filepath.Separator))
}

// logFSMkdir writes one path-free line per mkdir attempt. The outcome is one of
// created, invalid, refused, exists or failed; a refused sensitive path is
// never echoed.
func (s *Server) logFSMkdir(outcome string) {
	logw := s.opts.LogWriter
	if logw == nil {
		logw = os.Stderr
	}
	fmt.Fprintf(logw, "konsolai web: fs mkdir: %s\n", outcome)
}
