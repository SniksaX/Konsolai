package web_test

// WEB-32 A3: the read-only session file API and the shared link resolver.
//
// GET  /api/sessions/{id}/file?path=<rel>          -> one file payload
// POST /api/sessions/{id}/files/resolve {paths:[]} -> resolved link batch
//
// Every target is confined to the session's workspace root: cleaned, joined to
// the root, symlink-resolved, refused outside the root (including a symlink
// escape), refused for .git internals and for the sensitive read denylist
// (.env*, keys, secrets and the profile's extra_read_deny entries). The trace
// records the path and size only, never the contents.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// filesReadBody is the GET /file contract.
type filesReadBody struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Binary    bool   `json:"binary"`
	Truncated bool   `json:"truncated"`
	Language  string `json:"language"`
	Text      string `json:"text"`
}

type filesResolvedEntry struct {
	Input     string `json:"input"`
	Path      string `json:"path"`
	LineStart int    `json:"line_start"`
	LineEnd   int    `json:"line_end"`
}

type filesResolveBody struct {
	Resolved []filesResolvedEntry `json:"resolved"`
}

// newFilesTestSession creates one stored session whose workspace is the
// server's throwaway project directory.
func newFilesTestSession(t *testing.T, site *approvalServer) string {
	t.Helper()
	id, err := site.sessions.CreateSession(context.Background(), store.NewSession{
		Profile: "web-approval", Title: "file api", CWD: site.projectDir, Mode: "answer",
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	return id
}

// writeProjectFile writes one file below the project directory.
func writeProjectFile(t *testing.T, site *approvalServer, rel string, content []byte) {
	t.Helper()
	path := filepath.Join(site.projectDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

// filesGet requests one file and returns the status and raw body.
func filesGet(t *testing.T, site *approvalServer, client *http.Client, sessionID, rawPath string) (int, []byte) {
	t.Helper()
	rawURL := site.base + "/api/sessions/" + url.PathEscape(sessionID) + "/file?path=" + url.QueryEscape(rawPath)
	resp, err := client.Get(rawURL)
	if err != nil {
		t.Fatalf("GET file %q: %v", rawPath, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// filesResolve POSTs one resolve batch.
func filesResolve(t *testing.T, site *approvalServer, client *http.Client, sessionID string, paths []string) (int, []byte) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"paths": paths})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, site.base+"/api/sessions/"+url.PathEscape(sessionID)+"/files/resolve", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST resolve: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// decodeFilesBody decodes one successful file payload.
func decodeFilesBody(t *testing.T, raw []byte) filesReadBody {
	t.Helper()
	var body filesReadBody
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode file body %s: %v", raw, err)
	}
	return body
}

// fileErrorCode extracts the {error:{code}} value of a refusal.
func fileErrorCode(t *testing.T, raw []byte) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return ""
	}
	return body.Error.Code
}

// TestFilesBootstrapCapability pins the bootstrap field the page uses to enable
// the file API surface.
func TestFilesBootstrapCapability(t *testing.T) {
	site := startApprovalServer(t)
	resp, err := site.browser.Get(site.base + "/api/bootstrap")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bootstrap status %d: %s", resp.StatusCode, raw)
	}
	var body struct {
		Capabilities map[string]bool `json:"capabilities"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if !body.Capabilities["files"] {
		t.Fatalf("bootstrap capabilities.files = false, want true: %s", raw)
	}
}

// TestFilesRoutesRequireAuthAndMethods covers the shared security envelope:
// key auth, the method-specific routes and the plain JSON 405/404 answers.
func TestFilesRoutesRequireAuthAndMethods(t *testing.T) {
	site := startApprovalServer(t)
	sessionID := newFilesTestSession(t, site)
	writeProjectFile(t, site, "a.txt", []byte("hello"))

	// No key: the same 401 as every API route.
	noKey := &http.Client{}
	resp, err := noKey.Get(site.base + "/api/sessions/" + sessionID + "/file?path=a.txt")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("key-less file read status %d, want 401", resp.StatusCode)
	}

	// Unknown session.
	status, raw := filesGet(t, site, site.browser, "does-not-exist", "a.txt")
	if status != http.StatusNotFound {
		t.Fatalf("unknown session status %d body %s, want 404", status, raw)
	}

	// Wrong methods answer the standard JSON error, not the mux text 405.
	putReq, err := http.NewRequest(http.MethodPut, site.base+"/api/sessions/"+sessionID+"/file?path=a.txt", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err = site.browser.Do(putReq)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("PUT file status %d, want 405", resp.StatusCode)
	}
	getReq, err := http.NewRequest(http.MethodGet, site.base+"/api/sessions/"+sessionID+"/files/resolve", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err = site.browser.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET resolve status %d body %s, want 405", resp.StatusCode, raw)
	}
	if code := fileErrorCode(t, raw); code != "bad_request" {
		t.Fatalf("GET resolve error code %q, want bad_request", code)
	}

	// The resolve route requires the same CSRF Origin as every POST: a client
	// with the key but no Origin is refused.
	noOrigin := &http.Client{Transport: sameOriginTransport{base: http.DefaultTransport, key: keyOf(site.browser)}}
	body, _ := json.Marshal(map[string]any{"paths": []string{"a.txt"}})
	postReq, err := http.NewRequest(http.MethodPost, site.base+"/api/sessions/"+sessionID+"/files/resolve", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	postReq.Header.Set("Content-Type", "application/json")
	resp, err = noOrigin.Do(postReq)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("resolve without Origin status %d, want 403", resp.StatusCode)
	}
}

// TestFilesReadTextContract pins the text payload: relative slash path, size,
// language from the extension, raw contents and the non-truncated defaults.
func TestFilesReadTextContract(t *testing.T) {
	site := startApprovalServer(t)
	sessionID := newFilesTestSession(t, site)
	goSource := "package main\n\nfunc main() { println(\"hi\") }\n"
	writeProjectFile(t, site, "src/main.go", []byte(goSource))
	writeProjectFile(t, site, "README.md", []byte("# Title\n\nbody\n"))
	writeProjectFile(t, site, "notes.txt", []byte("plain text\n"))
	writeProjectFile(t, site, "noext", []byte("x\n"))

	cases := []struct {
		rel      string
		language string
		text     string
	}{
		{rel: "src/main.go", language: "go", text: goSource},
		{rel: "README.md", language: "markdown", text: "# Title\n\nbody\n"},
		{rel: "notes.txt", language: "text", text: "plain text\n"},
		{rel: "noext", language: "", text: "x\n"},
	}
	for _, tc := range cases {
		status, raw := filesGet(t, site, site.browser, sessionID, tc.rel)
		if status != http.StatusOK {
			t.Fatalf("%s status %d body %s", tc.rel, status, raw)
		}
		body := decodeFilesBody(t, raw)
		if body.Path != tc.rel {
			t.Errorf("%s path %q, want the relative slash path %q", tc.rel, body.Path, tc.rel)
		}
		if body.Size != int64(len(tc.text)) {
			t.Errorf("%s size %d, want %d", tc.rel, body.Size, len(tc.text))
		}
		if body.Binary || body.Truncated {
			t.Errorf("%s binary=%v truncated=%v, want false/false", tc.rel, body.Binary, body.Truncated)
		}
		if body.Language != tc.language {
			t.Errorf("%s language %q, want %q", tc.rel, body.Language, tc.language)
		}
		if body.Text != tc.text {
			t.Errorf("%s text %q, want %q", tc.rel, body.Text, tc.text)
		}
	}
}

// TestFilesReadConfinement is the security matrix: every hostile target is
// refused with a generic error, and the refusal never echoes a file body.
func TestFilesReadConfinement(t *testing.T) {
	site := startApprovalServer(t)
	sessionID := newFilesTestSession(t, site)

	// A sibling file outside the workspace root (the temp parent of the
	// project directory) and a symlink that points at it.
	outsideDir := t.TempDir()
	outside := filepath.Join(outsideDir, "outside-secret.txt")
	if err := os.WriteFile(outside, []byte("OUTSIDE-CONTENT-MARKER"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(site.projectDir, "escape-dir")); err != nil {
		t.Fatal(err)
	}
	writeProjectFile(t, site, ".git/config", []byte("[core]\n"))
	writeProjectFile(t, site, ".env", []byte("API_KEY=SECRET-ENV-MARKER\n"))
	writeProjectFile(t, site, ".env.local", []byte("API_KEY=SECRET-ENV-MARKER\n"))
	writeProjectFile(t, site, "id_rsa", []byte("-----BEGIN KEY-----\n"))
	writeProjectFile(t, site, "server.pem", []byte("-----BEGIN CERTIFICATE-----\n"))
	writeProjectFile(t, site, "sub/inside.txt", []byte("inside\n"))

	// Relative traversal to the project directory's sibling file.
	parentFile := filepath.Join(filepath.Dir(site.projectDir), "outside-"+filepath.Base(outsideDir)+".txt")
	if err := os.WriteFile(parentFile, []byte("OUTSIDE-CONTENT-MARKER"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(parentFile) })
	traversal := "../" + filepath.Base(parentFile)

	cases := []struct {
		name   string
		path   string
		status int
	}{
		{name: "parent traversal", path: traversal, status: http.StatusBadRequest},
		{name: "absolute outside", path: outside, status: http.StatusBadRequest},
		{name: "symlink escapes the root", path: "escape-dir/outside-secret.txt", status: http.StatusBadRequest},
		{name: "git internals", path: ".git/config", status: http.StatusBadRequest},
		{name: "dotenv", path: ".env", status: http.StatusBadRequest},
		{name: "dotenv profile", path: ".env.local", status: http.StatusBadRequest},
		{name: "private key", path: "id_rsa", status: http.StatusBadRequest},
		{name: "certificate", path: "server.pem", status: http.StatusBadRequest},
		{name: "empty path", path: " ", status: http.StatusBadRequest},
		{name: "directory", path: "sub", status: http.StatusBadRequest},
		{name: "missing file", path: "missing.txt", status: http.StatusBadRequest},
		{name: "nul byte", path: "sub/inside.txt\x00", status: http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, raw := filesGet(t, site, site.browser, sessionID, tc.path)
			if status != tc.status {
				t.Fatalf("status %d body %s, want %d", status, raw, tc.status)
			}
			if code := fileErrorCode(t, raw); code == "" {
				t.Fatalf("refusal is not the standard error envelope: %s", raw)
			}
			for _, leak := range []string{"OUTSIDE-CONTENT-MARKER", "SECRET-ENV-MARKER", "BEGIN KEY"} {
				if bytes.Contains(raw, []byte(leak)) {
					t.Fatalf("%s refusal leaked contents: %s", tc.name, raw)
				}
			}
		})
	}

	// The legitimate file inside the root still reads.
	status, raw := filesGet(t, site, site.browser, sessionID, "sub/inside.txt")
	if status != http.StatusOK {
		t.Fatalf("inside file status %d body %s", status, raw)
	}
	if text := decodeFilesBody(t, raw).Text; text != "inside\n" {
		t.Fatalf("inside text %q", text)
	}
}

// TestFilesReadLargeFileTruncates keeps the response bounded: the first 1 MB
// is returned, truncated is true and size is the full file size.
func TestFilesReadLargeFileTruncates(t *testing.T) {
	site := startApprovalServer(t)
	sessionID := newFilesTestSession(t, site)
	full := bytes.Repeat([]byte("A"), 1<<20+4096)
	full[0] = 'Z'
	writeProjectFile(t, site, "large.txt", full)

	status, raw := filesGet(t, site, site.browser, sessionID, "large.txt")
	if status != http.StatusOK {
		t.Fatalf("status %d body %s", status, raw)
	}
	body := decodeFilesBody(t, raw)
	if !body.Truncated {
		t.Fatal("large.txt is not marked truncated")
	}
	if body.Size != int64(len(full)) {
		t.Fatalf("size %d, want the full %d", body.Size, len(full))
	}
	if len(body.Text) != 1<<20 {
		t.Fatalf("text is %d bytes, want the first 1 MB", len(body.Text))
	}
	if body.Text[0] != 'Z' || body.Text != string(full[:1<<20]) {
		t.Fatal("the truncated text is not the file's first 1 MB")
	}
}

// TestFilesReadBinaryAndImage covers the binary and image branches of the
// same contract: an image becomes a self-contained data: URI (CSP img-src
// 'self' data:), a non-image binary is a size-only payload with no text, and
// SVG stays text so it is never executed as an image document.
func TestFilesReadBinaryAndImage(t *testing.T) {
	site := startApprovalServer(t)
	sessionID := newFilesTestSession(t, site)

	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x01, 0x02, 0x03}
	writeProjectFile(t, site, "assets/dot.png", png)
	writeProjectFile(t, site, "blob.bin", []byte{0x00, 0x01, 0xff, 0x00, 'x'})
	svg := []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"><rect width=\"1\" height=\"1\"/></svg>")
	writeProjectFile(t, site, "icon.svg", svg)

	status, raw := filesGet(t, site, site.browser, sessionID, "assets/dot.png")
	if status != http.StatusOK {
		t.Fatalf("image status %d body %s", status, raw)
	}
	image := decodeFilesBody(t, raw)
	if !image.Binary || image.Language != "image" {
		t.Fatalf("image binary=%v language=%q, want true/image", image.Binary, image.Language)
	}
	if image.Size != int64(len(png)) {
		t.Fatalf("image size %d, want %d", image.Size, len(png))
	}
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(image.Text, prefix) {
		t.Fatalf("image text %q is not a data: URI", image.Text)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(image.Text, prefix))
	if err != nil {
		t.Fatalf("image data URI is not base64: %v", err)
	}
	if !bytes.Equal(decoded, png) {
		t.Fatalf("image bytes do not round-trip: %v", decoded)
	}

	status, raw = filesGet(t, site, site.browser, sessionID, "blob.bin")
	if status != http.StatusOK {
		t.Fatalf("binary status %d body %s", status, raw)
	}
	binary := decodeFilesBody(t, raw)
	if !binary.Binary || binary.Text != "" || binary.Language != "" {
		t.Fatalf("binary=%v text=%q language=%q, want true/empty/empty", binary.Binary, binary.Text, binary.Language)
	}
	if binary.Size != 5 {
		t.Fatalf("binary size %d, want 5", binary.Size)
	}

	status, raw = filesGet(t, site, site.browser, sessionID, "icon.svg")
	if status != http.StatusOK {
		t.Fatalf("svg status %d body %s", status, raw)
	}
	svgBody := decodeFilesBody(t, raw)
	if svgBody.Binary || svgBody.Language != "svg" || svgBody.Text != string(svg) {
		t.Fatalf("svg binary=%v language=%q text=%q", svgBody.Binary, svgBody.Language, svgBody.Text)
	}
}

// TestFilesResolveBatch pins the batch link contract: every input is resolved
// against the session workspace, line suffixes and #L forms are understood,
// and unresolved/refused inputs are omitted (never an error for the batch).
func TestFilesResolveBatch(t *testing.T) {
	site := startApprovalServer(t)
	sessionID := newFilesTestSession(t, site)
	lines := strings.Repeat("line\n", 40)
	writeProjectFile(t, site, "a.go", []byte(lines))
	writeProjectFile(t, site, "src/b.ts", []byte("export const b = 1;\n"))
	writeProjectFile(t, site, "c.md", []byte("# c\n"))
	writeProjectFile(t, site, ".env", []byte("SECRET=1\n"))

	inputs := []string{
		"a.go:12-20",
		"./src/b.ts#L3",
		"c.md#L5-L8",
		"a.go",
		"../outside.go",
		".env",
		"missing.go",
		"src",
	}
	status, raw := filesResolve(t, site, site.browser, sessionID, inputs)
	if status != http.StatusOK {
		t.Fatalf("resolve status %d body %s", status, raw)
	}
	var body filesResolveBody
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode resolve %s: %v", raw, err)
	}
	want := []filesResolvedEntry{
		{Input: "a.go:12-20", Path: "a.go", LineStart: 12, LineEnd: 20},
		{Input: "./src/b.ts#L3", Path: "src/b.ts", LineStart: 3, LineEnd: 3},
		{Input: "c.md#L5-L8", Path: "c.md", LineStart: 5, LineEnd: 8},
		{Input: "a.go", Path: "a.go", LineStart: 0, LineEnd: 0},
	}
	if len(body.Resolved) != len(want) {
		t.Fatalf("resolved %s, want %d entries: %s", raw, len(want), raw)
	}
	for index := range want {
		if body.Resolved[index] != want[index] {
			t.Fatalf("entry %d = %+v, want %+v", index, body.Resolved[index], want[index])
		}
	}
	for _, refused := range []string{"../outside.go", ".env", "missing.go", "src"} {
		for _, entry := range body.Resolved {
			if entry.Input == refused {
				t.Fatalf("refused input %q was resolved: %+v", refused, entry)
			}
		}
	}
}

// TestFilesResolveLimits covers the batch bounds and the JSON body contract.
func TestFilesResolveLimits(t *testing.T) {
	site := startApprovalServer(t)
	sessionID := newFilesTestSession(t, site)
	writeProjectFile(t, site, "a.txt", []byte("a"))

	many := make([]string, 201)
	for index := range many {
		many[index] = "a.txt"
	}
	status, raw := filesResolve(t, site, site.browser, sessionID, many)
	if status != http.StatusBadRequest {
		t.Fatalf("201 paths status %d body %s, want 400", status, raw)
	}

	// A malformed body is refused before any resolution.
	req, err := http.NewRequest(http.MethodPost, site.base+"/api/sessions/"+sessionID+"/files/resolve", strings.NewReader("{"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := site.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed body status %d, want 400", resp.StatusCode)
	}
}

// TestFilesResolveSkipsEntriesItCannotRead: one entry that is not a path (a
// number, null, an object) is skipped like any unresolvable input; it never
// fails the whole batch.
func TestFilesResolveSkipsEntriesItCannotRead(t *testing.T) {
	site := startApprovalServer(t)
	sessionID := newFilesTestSession(t, site)
	writeProjectFile(t, site, "a.txt", []byte("a"))

	body := `{"paths":["a.txt",5,null,{"x":1},["b"],"missing.txt","a.txt:1"]}`
	req, err := http.NewRequest(http.MethodPost, site.base+"/api/sessions/"+sessionID+"/files/resolve", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := site.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d body %s, want 200", resp.StatusCode, raw)
	}
	var got filesResolveBody
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	want := []filesResolvedEntry{
		{Input: "a.txt", Path: "a.txt"},
		{Input: "a.txt:1", Path: "a.txt", LineStart: 1, LineEnd: 1},
	}
	if len(got.Resolved) != len(want) || got.Resolved[0] != want[0] || got.Resolved[1] != want[1] {
		t.Fatalf("resolved %s, want %+v", raw, want)
	}
}

// TestFilesReadTraceNeverContents proves the trace records the path and size
// only: the file body must never appear in a trace line.
func TestFilesReadTraceNeverContents(t *testing.T) {
	site := startApprovalServer(t)
	sessionID := newFilesTestSession(t, site)
	const marker = "TRACE-CONTENT-MARKER-9f3a"
	writeProjectFile(t, site, "trace.txt", []byte("line one\n"+marker+"\n"))

	var buf lockedBuffer
	logger, err := trace.Open(t.TempDir(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		trace.Install(nil)
		logger.Close()
	})

	status, raw := filesGet(t, site, site.browser, sessionID, "trace.txt")
	if status != http.StatusOK {
		t.Fatalf("status %d body %s", status, raw)
	}
	lines := buf.String()
	if !strings.Contains(lines, "file") || !strings.Contains(lines, "read") {
		t.Fatalf("no file read trace line: %q", lines)
	}
	if !strings.Contains(lines, "path=trace.txt") && !strings.Contains(lines, "trace.txt") {
		t.Fatalf("trace line does not name the path: %q", lines)
	}
	if !strings.Contains(lines, "size=") {
		t.Fatalf("trace line does not record the size: %q", lines)
	}
	if strings.Contains(lines, marker) || strings.Contains(lines, "line one") {
		t.Fatalf("trace leaked the file contents: %q", lines)
	}
}

// TestFilesSessionWorkspaceUnavailable keeps the plain answer when the stored
// workspace no longer exists.
func TestFilesSessionWorkspaceUnavailable(t *testing.T) {
	site := startApprovalServer(t)
	gone := filepath.Join(t.TempDir(), "gone")
	if err := os.MkdirAll(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	id, err := site.sessions.CreateSession(context.Background(), store.NewSession{
		Profile: "web-approval", Title: "gone", CWD: gone, Mode: "answer",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	status, raw := filesGet(t, site, site.browser, id, "a.txt")
	if status != http.StatusNotFound {
		t.Fatalf("missing workspace status %d body %s, want 404", status, raw)
	}
}
