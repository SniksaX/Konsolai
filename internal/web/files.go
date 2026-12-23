package web

// WEB-32 A3: read-only session file API and the shared file-link resolver.
//
//	GET  /api/sessions/{id}/file?path=<rel>            -> one file payload
//	POST /api/sessions/{id}/files/resolve {paths: []}  -> resolved link batch
//
// Both routes are human-only: no model tool exposes them. They sit behind the
// same token cookie, Host/Origin and CSP middleware as every other route, and
// they never write anything.
//
// Confinement: a target is a workspace-relative path only. It is cleaned,
// joined to the session's stored workspace root, symlink-resolved and then
// refused unless it is still inside that root. The .git internals, the
// sensitive read denylist (keys, .env*, .netrc, the Konsolai secrets directory
// and every profile safety.extra_read_deny prefix) are refused too. A refusal
// is a generic error: it never echoes the path, the file list or the contents.
//
// Payload contract (GET):
//
//	{"path": "<relative slash path>", "size": <full bytes>,
//	 "binary": <bool>, "truncated": <bool>, "language": "<kind>",
//	 "text": "<contents, or a data: URI for raster images>"}
//
// Text is bounded to the first 1 MiB (truncated=true, size is still the full
// size). A non-image binary file answers binary=true with empty text. A raster
// image is binary=true, language="image" and text is a self-contained
// data:image/<type>;base64 URI (allowed by the CSP img-src 'self' data:); the
// image is never rendered as HTML. SVG is a text file (language "svg") so it is
// shown as source, never as an image document.
//
// The trace records one line per file read with the session, the relative path
// and the size only — never the contents.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/trace"
)

const (
	// fileReadMaxBytes bounds one file payload's contents (the first 1 MiB).
	fileReadMaxBytes = 1 << 20
	// filePeekBytes is the binary sniff window.
	filePeekBytes = 8192
	// fileResolveMaxPaths bounds one link-resolution batch.
	fileResolveMaxPaths = 200
	// fileResolveMaxBody bounds the resolve request body.
	fileResolveMaxBody = 64 << 10
	// filePathMaxLen bounds one requested path string.
	filePathMaxLen = 512
	// fileLineMax bounds a parsed line number.
	fileLineMax = 10_000_000
)

// fileImageMIME maps the raster extensions that become a data: URI preview.
// SVG is intentionally absent: it is a text/source file.
var fileImageMIME = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".bmp":  "image/bmp",
	".ico":  "image/x-icon",
}

// fileLanguages maps a lower-case extension to the language label the page
// uses for the code view and its highlighter.
var fileLanguages = map[string]string{
	".go": "go", ".ts": "typescript", ".tsx": "tsx", ".mts": "typescript", ".cts": "typescript",
	".js": "javascript", ".mjs": "javascript", ".cjs": "javascript", ".jsx": "jsx",
	".json": "json", ".md": "markdown", ".markdown": "markdown", ".mdx": "markdown",
	".css": "css", ".scss": "css", ".html": "html", ".htm": "html", ".xml": "xml",
	".svg": "svg", ".yaml": "yaml", ".yml": "yaml", ".sh": "shell", ".bash": "shell",
	".zsh": "shell", ".fish": "shell", ".py": "python", ".rb": "ruby", ".rs": "rust",
	".java": "java", ".kt": "kotlin", ".c": "c", ".h": "c", ".cc": "cpp", ".cpp": "cpp",
	".hpp": "cpp", ".cs": "csharp", ".php": "php", ".swift": "swift", ".sql": "sql",
	".toml": "toml", ".ini": "ini", ".cfg": "ini", ".conf": "ini", ".txt": "text",
	".log": "text", ".csv": "text", ".tsv": "text", ".mjsx": "javascript",
}

// filePathError is one generic refusal: a status, the API error code and a
// short stable message. Nothing user-specific is carried.
type filePathError struct {
	status int
	code   string
	text   string
}

// fileReadJSON is the GET /file payload.
type fileReadJSON struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Binary    bool   `json:"binary"`
	Truncated bool   `json:"truncated"`
	Language  string `json:"language"`
	Text      string `json:"text"`
}

// fileResolvedJSON is one resolved entry of the POST /files/resolve answer.
type fileResolvedJSON struct {
	Input     string `json:"input"`
	Path      string `json:"path"`
	LineStart int    `json:"line_start"`
	LineEnd   int    `json:"line_end"`
}

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		s.registerFileRoutes(mux)
	})
}

// registerFileRoutes mounts the two method-specific routes with a generic
// fallback so a wrong method answers the standard JSON error instead of the
// mux's text 405. They are more specific than the historical
// /api/sessions/ prefix and never shadow the session detail route.
func (s *Server) registerFileRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/sessions/{id}/file", s.fileHTTP)
	mux.HandleFunc("/api/sessions/{id}/file", fileMethodNotAllowed)
	mux.HandleFunc("POST /api/sessions/{id}/files/resolve", s.fileResolveHTTP)
	mux.HandleFunc("/api/sessions/{id}/files/resolve", fileMethodNotAllowed)
}

// fileMethodNotAllowed answers a wrong method with the standard JSON error.
func fileMethodNotAllowed(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
}

// fileInvalid and fileInternal build the bounded refusal set the documented
// contract uses (404 only for an unknown session; 400 for a missing or unsafe
// path). The messages are deliberately generic: they never name a path, the
// workspace root or the file's contents.
func fileInvalid() *filePathError {
	return &filePathError{status: http.StatusBadRequest, code: "bad_request", text: "invalid path"}
}

func fileInternal() *filePathError {
	return &filePathError{status: http.StatusInternalServerError, code: "internal", text: "could not read the file"}
}

// fileSessionRoot resolves the session's stored workspace root. A missing
// session and a missing/renamed workspace both answer the same 404 so the API
// never leaks whether an id exists.
func (s *Server) fileSessionRoot(r *http.Request, id string) (string, bool) {
	if s.opts.Sessions == nil || strings.TrimSpace(id) == "" || strings.ContainsAny(id, "/\\") {
		return "", false
	}
	sess, err := s.opts.Sessions.SessionByID(r.Context(), id)
	if err != nil {
		return "", false
	}
	root := strings.TrimSpace(sess.CWD)
	if root == "" {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(root))
	if err != nil {
		return "", false
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", false
	}
	return resolved, true
}

// sessionFolder is a session's folder below its project root, or "" at the root.
// The paths of file changes start at the root, those of the file routes at the
// session's folder.
func sessionFolder(cwd string) string {
	if cwd == "" {
		return ""
	}
	rel, err := filepath.Rel(repo.Root(cwd), cwd)
	if err != nil || rel == "." {
		return ""
	}
	return filepath.ToSlash(rel)
}

// fileHTTP answers GET /api/sessions/{id}/file?path=<rel>.
func (s *Server) fileHTTP(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	root, ok := s.fileSessionRoot(r, id)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	resolved, rel, pathErr := s.resolveSessionFile(root, r.URL.Query().Get("path"))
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
	trace.Info("file", "read", "session", id, "path", rel, "size", payload.Size)
	writeJSON(w, http.StatusOK, payload)
}

// fileResolveHTTP answers POST /api/sessions/{id}/files/resolve. One batch,
// one confinement pass per input; an unresolved input is omitted instead of
// failing the whole batch.
func (s *Server) fileResolveHTTP(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	root, ok := s.fileSessionRoot(r, id)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	// Each entry is decoded on its own: one that is not a string is skipped
	// like any unresolvable input instead of failing the whole batch.
	var body struct {
		Paths []json.RawMessage `json:"paths"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, fileResolveMaxBody))
	if err := decoder.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid request body")
		return
	}
	if len(body.Paths) > fileResolveMaxPaths {
		writeError(w, http.StatusBadRequest, "bad_request", "too many paths")
		return
	}
	resolved := make([]fileResolvedJSON, 0, len(body.Paths))
	for _, entry := range body.Paths {
		var input string
		if json.Unmarshal(entry, &input) != nil {
			continue
		}
		rawPath, lineStart, lineEnd, ok := fileParseLink(input)
		if !ok {
			continue
		}
		_, rel, pathErr := s.resolveSessionFile(root, rawPath)
		if pathErr != nil {
			continue
		}
		resolved = append(resolved, fileResolvedJSON{
			Input: input, Path: rel, LineStart: lineStart, LineEnd: lineEnd,
		})
	}
	trace.Info("file", "resolve", "session", id, "count", len(resolved))
	writeJSON(w, http.StatusOK, map[string]any{"resolved": resolved})
}

// resolveSessionFile validates one workspace-relative path against a resolved
// root and returns the symlink-resolved absolute path plus the clean relative
// slash path. It never touches the file contents.
func (s *Server) resolveSessionFile(root, raw string) (string, string, *filePathError) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > filePathMaxLen || strings.ContainsRune(raw, 0) {
		return "", "", fileInvalid()
	}
	if filepath.IsAbs(raw) {
		return "", "", fileInvalid()
	}
	clean := filepath.Clean(raw)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", "", fileInvalid()
	}
	rel := filepath.ToSlash(clean)
	if fileHasGitSegment(rel) {
		return "", "", fileInvalid()
	}
	target := filepath.Join(root, filepath.FromSlash(rel))
	// A missing file, a permission error, a symlink loop, an escape or a
	// refused sensitive target all answer the same generic 400: the page shows
	// one plain "not available" message and nothing about the filesystem leaks.
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", "", fileInvalid()
	}
	inside, err := filepath.Rel(root, resolved)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) || filepath.IsAbs(inside) {
		return "", "", fileInvalid()
	}
	resolvedRel := filepath.ToSlash(inside)
	if resolvedRel == "." || fileHasGitSegment(resolvedRel) {
		return "", "", fileInvalid()
	}
	if s.filePathRefused(resolved) {
		return "", "", fileInvalid()
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return "", "", fileInvalid()
	}
	return resolved, resolvedRel, nil
}

// fileHasGitSegment reports whether a relative path names a .git component.
func fileHasGitSegment(rel string) bool {
	for _, segment := range strings.Split(rel, "/") {
		if strings.EqualFold(segment, ".git") {
			return true
		}
	}
	return false
}

// filePathRefused reports whether the resolved file is in the sensitive read
// denylist: the shared safety list (keys, .netrc, home credential dirs), the
// .env family, and the profile's refused prefixes (the Konsolai secrets file,
// safety.extra_read_deny).
func (s *Server) filePathRefused(abs string) bool {
	if safety.SensitiveRead(abs) {
		return true
	}
	base := filepath.Base(abs)
	lower := strings.ToLower(base)
	if base == ".env" || strings.HasPrefix(lower, ".env.") {
		return true
	}
	if scope, err := s.fsScope(); err == nil && scope.refused(abs) {
		return true
	}
	return false
}

// readSessionFile builds one payload. It reads at most fileReadMaxBytes and
// keeps the full size in the answer, so the page can say "first 1 MB of N MB".
func readSessionFile(abs, rel string) (fileReadJSON, *filePathError) {
	file, err := os.Open(abs)
	if err != nil {
		return fileReadJSON{}, fileInternal()
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return fileReadJSON{}, fileInternal()
	}
	size := info.Size()
	ext := strings.ToLower(filepath.Ext(abs))

	// Raster images: the page needs bytes, so the payload is a data: URI. The
	// markup is <img src> only (CSP img-src 'self' data:); the bytes are never
	// interpreted as HTML/script.
	if mime, isImage := fileImageMIME[ext]; isImage {
		data, err := io.ReadAll(io.LimitReader(file, fileReadMaxBytes))
		if err != nil {
			return fileReadJSON{}, fileInternal()
		}
		return fileReadJSON{
			Path: rel, Size: size, Binary: true, Truncated: size > int64(len(data)),
			Language: "image",
			Text:     "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data),
		}, nil
	}

	// Peek: NUL bytes or invalid UTF-8 mean a binary file. The page shows a
	// size-only note for it; the contents stay on the server.
	peek := make([]byte, filePeekBytes)
	n, err := io.ReadFull(file, peek)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return fileReadJSON{}, fileInternal()
	}
	peek = peek[:n]
	if bytes.IndexByte(peek, 0) >= 0 || !utf8.Valid(peek) {
		return fileReadJSON{
			Path: rel, Size: size, Binary: true, Truncated: size > fileReadMaxBytes,
		}, nil
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return fileReadJSON{}, fileInternal()
	}
	data, err := io.ReadAll(io.LimitReader(file, fileReadMaxBytes))
	if err != nil {
		return fileReadJSON{}, fileInternal()
	}
	return fileReadJSON{
		Path: rel, Size: size, Binary: false, Truncated: size > int64(len(data)),
		Language: fileLanguage(ext), Text: string(data),
	}, nil
}

// fileLanguage maps an extension to the page language label ("" when unknown).
func fileLanguage(ext string) string {
	if language, ok := fileLanguages[ext]; ok {
		return language
	}
	return ""
}

// fileParseLink splits one inline-code/markdown link input into the file path
// and an optional 1-based line range. Accepted suffixes are ":12", ":12-20",
// "#L12" and "#L12-L20"; anything else leaves the whole input as the path.
func fileParseLink(input string) (string, int, int, bool) {
	text := strings.TrimSpace(input)
	text = strings.Trim(text, "`")
	if text == "" || len(text) > filePathMaxLen {
		return "", 0, 0, false
	}
	pathPart := text
	lineStart, lineEnd := 0, 0
	if index := strings.LastIndex(text, "#L"); index > 0 {
		if start, end, ok := fileParseLineRange(text[index+2:], "-L"); ok {
			pathPart = text[:index]
			lineStart, lineEnd = start, end
		}
	} else if index := strings.LastIndex(text, ":"); index > 0 {
		if start, end, ok := fileParseLineRange(text[index+1:], "-"); ok {
			pathPart = text[:index]
			lineStart, lineEnd = start, end
		}
	}
	pathPart = strings.TrimSpace(pathPart)
	if pathPart == "" || len(pathPart) > filePathMaxLen {
		return "", 0, 0, false
	}
	return pathPart, lineStart, lineEnd, true
}

// fileParseLineRange parses "12", "12-20" (sep defaults to "-") or the #L form
// "12-L20"; start and end are validated and end defaults to start.
func fileParseLineRange(raw, separator string) (int, int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, 0, false
	}
	parts := strings.SplitN(raw, separator, 2)
	start, ok := fileParseLineNumber(parts[0])
	if !ok {
		return 0, 0, false
	}
	end := start
	if len(parts) == 2 {
		end, ok = fileParseLineNumber(parts[1])
		if !ok || end < start {
			return 0, 0, false
		}
	}
	return start, end, true
}

func fileParseLineNumber(raw string) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 8 {
		return 0, false
	}
	value := 0
	for _, ch := range raw {
		if ch < '0' || ch > '9' {
			return 0, false
		}
		value = value*10 + int(ch-'0')
	}
	if value < 1 || value > fileLineMax {
		return 0, false
	}
	return value, true
}
