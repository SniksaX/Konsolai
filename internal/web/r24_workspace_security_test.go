package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// The WEB-24 F2/F3 security pass: the workspace check and the turn workspace are
// human-only routes behind the cookie/Host/Origin middleware, a GET changes no
// state, refusals carry the plain reason (never a path or internals), the exact
// filesystem root is refused while its descendants are ordinary paths, and a
// protected tree wins over the system rule when a path is both.
const (
	r24SecSystemMessage    = "That folder is a system location; the agent could not safely write there. Pick a folder under your home or a project directory."
	r24SecSensitiveMessage = "That folder is protected: it holds credentials or private data, so the agent cannot use it as a workspace."
)

// r24SecDo performs one authenticated request with an optional Host/Origin
// override and returns the status and body.
func r24SecDo(t *testing.T, site *r5Site, method, path string, body []byte, host, origin string) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, site.base+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if host != "" {
		req.Host = host
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := site.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, raw
}

// r24SecLoopbackOrigin is the matching loopback Origin of one site.
func r24SecLoopbackOrigin(site *r5Site) string {
	return "http://" + strings.TrimPrefix(site.base, "http://")
}

// r24SecSessionCount returns how many sessions the server would list.
func r24SecSessionCount(t *testing.T, site *r5Site) int {
	t.Helper()
	resp, raw := site.r5Do(http.MethodGet, "/api/sessions", nil, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/sessions: %d %s", resp.StatusCode, raw)
	}
	var body struct {
		Projects []struct {
			Sessions []any `json:"sessions"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode sessions %s: %v", raw, err)
	}
	count := 0
	for _, project := range body.Projects {
		count += len(project.Sessions)
	}
	return count
}

// TestR24WorkspaceHostAndExactRoot pins the Host check, the exact-root rule and
// the protected-over-system message precedence.
func TestR24WorkspaceHostAndExactRoot(t *testing.T) {
	home := r5Home(t)
	work := r5MustMkdir(t, filepath.Join(home, "work"))
	site := r5Start(t, Options{})

	// A foreign Host is refused before the handler, like every other route.
	status, raw := r24SecDo(t, site, http.MethodGet, "/api/fs/workspace?path="+pathQuery(work), nil, "evil.example", "")
	r5WantError(t, status, raw, http.StatusForbidden, "forbidden")

	// "/" is refused exactly; its descendants are ordinary paths, so a temp
	// directory under /tmp (below the root) is still a valid workspace.
	rootResp, rootRaw := site.r24Workspace("/")
	if rootResp.StatusCode != http.StatusForbidden {
		t.Fatalf("root workspace: %d %s", rootResp.StatusCode, rootRaw)
	}
	if _, message := r5ErrorCode(t, rootRaw); message != r24SecSystemMessage {
		t.Fatalf("root message %q", message)
	}
	if body := site.r24WorkspaceOK(t.TempDir()); body.Path == "" {
		t.Fatal("a /tmp descendant was refused; the root rule must be exact")
	}

	// A path that is both under a system root and inside a protected tree
	// reports the protected reason (the more specific cause).
	var systemHome string
	for _, candidate := range []string{"/var/tmp", "/tmp"} {
		if directory, err := os.MkdirTemp(candidate, "konsolai-r24-home-"); err == nil {
			systemHome = directory
			break
		}
	}
	if systemHome == "" {
		t.Skip("no writable system-root path for the precedence check")
	}
	t.Cleanup(func() { _ = os.RemoveAll(systemHome) })
	if _, err := os.Stat("/var/tmp"); err != nil || !strings.HasPrefix(systemHome, "/var/") {
		t.Skip("system-root precedence needs /var/tmp")
	}
	t.Setenv("HOME", systemHome)
	t.Setenv("KONSOLAI_CONFIG", filepath.Join(systemHome, ".config", "konsolai", "config.yaml"))
	sensitive := r5MustMkdir(t, filepath.Join(systemHome, ".ssh"))
	precSite := r5Start(t, Options{})
	precResp, precRaw := precSite.r24Workspace(sensitive)
	r5WantError(t, precResp.StatusCode, precRaw, http.StatusForbidden, "forbidden")
	if _, message := r5ErrorCode(t, precRaw); message != r24SecSensitiveMessage {
		t.Fatalf("both-rules message %q, want the protected reason", message)
	}

	// A GET never changes what the server would list.
	before := r24SecSessionCount(t, precSite)
	precSite.r24Workspace(work)
	if after := r24SecSessionCount(t, precSite); after != before {
		t.Fatalf("workspace GET changed the session list: %d -> %d", before, after)
	}
}

// TestR24TurnWorkspaceCSRF pins the turn-workspace half: a state-changing POST
// needs the matching loopback Origin (the CSRF rule), and a refused workspace
// creates no session and no turn.
func TestR24TurnWorkspaceCSRF(t *testing.T) {
	home := r5Home(t)
	work := r5MustMkdir(t, filepath.Join(home, "work"))
	sensitive := r5MustMkdir(t, filepath.Join(home, ".ssh"))
	svc := session.NewMemory(session.MemoryOptions{})
	site := r5Start(t, Options{
		Sessions: svc, Profile: "r24", CWD: t.TempDir(),
		StartTurn: func(_ context.Context, _ TurnRequest, _ event.Sink, _ interaction.Interactor) turn.Result {
			return turn.Result{}
		},
	})
	body := func(body map[string]any) []byte {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	loopback := r24SecLoopbackOrigin(site)

	// No Origin: the CSRF guard refuses before the handler and no session row
	// is created.
	status, raw := r24SecDo(t, site, http.MethodPost, "/api/turns", body(map[string]any{"text": "x", "workspace": work}), "", "")
	r5WantError(t, status, raw, http.StatusForbidden, "forbidden")
	if count := r24SecSessionCount(t, site); count != 0 {
		t.Fatalf("a CSRF-refused turn created %d sessions", count)
	}

	// A foreign Origin is refused the same way.
	status, raw = r24SecDo(t, site, http.MethodPost, "/api/turns", body(map[string]any{"text": "x", "workspace": work}), "", "http://evil.example")
	r5WantError(t, status, raw, http.StatusForbidden, "forbidden")
	if count := r24SecSessionCount(t, site); count != 0 {
		t.Fatalf("a foreign-Origin turn created %d sessions", count)
	}

	// A refused system workspace answers the plain reason with the matching
	// Origin and still creates nothing.
	status, raw = r24SecDo(t, site, http.MethodPost, "/api/turns", body(map[string]any{"text": "x", "workspace": "/etc"}), "", loopback)
	r5WantError(t, status, raw, http.StatusForbidden, "forbidden")
	if _, message := r5ErrorCode(t, raw); message != r24SecSystemMessage {
		t.Fatalf("turn system message %q", message)
	}
	if count := r24SecSessionCount(t, site); count != 0 {
		t.Fatalf("a refused-workspace turn created %d sessions", count)
	}

	// A protected workspace reports the protected reason.
	status, raw = r24SecDo(t, site, http.MethodPost, "/api/turns", body(map[string]any{"text": "x", "workspace": sensitive}), "", loopback)
	r5WantError(t, status, raw, http.StatusForbidden, "forbidden")
	if _, message := r5ErrorCode(t, raw); message != r24SecSensitiveMessage {
		t.Fatalf("turn protected message %q", message)
	}

	// The same request with a safe workspace and the loopback Origin is
	// accepted, and the session's cwd is the resolved workspace.
	status, raw = r24SecDo(t, site, http.MethodPost, "/api/turns", body(map[string]any{"text": "x", "workspace": work}), "", loopback)
	if status != http.StatusCreated {
		t.Fatalf("safe workspace turn: %d %s", status, raw)
	}
	rows, err := svc.NumberedSessions(context.Background(), "r24", nil, work, 10, false)
	if err != nil || len(rows) == 0 {
		t.Fatalf("stored sessions: %v %v", rows, err)
	}
	if filepath.Clean(rows[0].CWD) != filepath.Clean(work) {
		t.Fatalf("session cwd %q, want the workspace %q", rows[0].CWD, work)
	}
}

// TestR24NoModelToolExposesTheBrowser pins the human-only rule: the file-browser
// and workspace decisions are web routes only, never a model-facing tool.
func TestR24NoModelToolExposesTheBrowser(t *testing.T) {
	registry := tools.NewRegistry(nil, io.Discard, nil, nil, nil)
	for _, name := range []string{"fs_list", "fs_mkdir", "fs_workspace", "workspace_open", "project_prefs"} {
		if spec, ok := registry.Get(name); ok && spec != nil {
			t.Fatalf("a model tool named %q exists", name)
		}
	}
}
