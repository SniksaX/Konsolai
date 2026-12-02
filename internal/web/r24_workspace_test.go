package web

// WEB-24 Track T: the functional contract of GET /api/fs/workspace, the check
// the page's workspace picker uses before it opens a folder. Track F owns the
// route-security matrix for this route and for POST /api/turns workspaces, and
// its r24_turn_workspace_test.go pins the turn-route rules; this file keeps the
// picker-side behaviour: $HOME and /tmp are allowed and resolved, system roots
// and sensitive folders are refused with a plain path-free reason, invalid paths
// are 400, the route is GET-only and it changes nothing on disk.
//
// $HOME and $KONSOLAI_CONFIG are throwaway test paths.
import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/session"
)

// r24WorkspaceSite builds one authenticated server over a throwaway $HOME.
func r24WorkspaceSite(t *testing.T) (*r5Site, string) {
	t.Helper()
	home := r5Home(t)
	cwd := r5MustMkdir(t, filepath.Join(home, "project"))
	return r5Start(t, Options{
		Sessions: session.NewMemory(session.MemoryOptions{}),
		CWD:      cwd, Profile: "r24-workspace",
		History: "not-saved", Approval: "ask",
		Models:    []Model{{Name: "main", Model: "test"}},
		LogWriter: io.Discard,
	}), home
}

// r24GetWorkspace calls GET /api/fs/workspace and decodes one answer.
func r24GetWorkspace(t *testing.T, site *r5Site, path string) (int, map[string]any, []byte) {
	t.Helper()
	resp, raw := w22Do(t, site, http.MethodGet, "/api/fs/workspace?path="+urlQuery(path), nil, "", "")
	var body map[string]any
	if resp.StatusCode == http.StatusOK {
		r5Decode(t, raw, &body)
	}
	return resp.StatusCode, body, raw
}

// TestR24FSWorkspaceRoute pins the picker's workspace check: $HOME and /tmp are
// allowed and resolved, every system root and descendant plus the sensitive
// directories are refused with a plain path-free reason, invalid paths are 400,
// the route is GET-only (JSON 405) and it changes nothing on disk. (Track F owns
// the route-security matrix; this is the functional contract.)
func TestR24FSWorkspaceRoute(t *testing.T) {
	site, home := r24WorkspaceSite(t)
	sensitive := r5MustMkdir(t, filepath.Join(home, ".ssh"))
	r5MustMkdir(t, filepath.Join(sensitive, "child"))
	file := filepath.Join(home, "plain.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := r24Tree(t, home)

	status, body, raw := r24GetWorkspace(t, site, home)
	if status != http.StatusOK {
		t.Fatalf("workspace check home: status %d body %s", status, raw)
	}
	if body["allowed"] != true || filepath.Clean(safeString(body["path"])) != filepath.Clean(home) {
		t.Fatalf("workspace check home: %v, want allowed and the resolved home", body)
	}
	if status, body, raw = r24GetWorkspace(t, site, "/tmp"); status != http.StatusOK || body["allowed"] != true {
		t.Fatalf("workspace check /tmp: status %d body %s", status, raw)
	}

	for _, path := range []string{"/", "/etc", "/etc/ssl", "/usr"} {
		status, _, raw := r24GetWorkspace(t, site, path)
		if status != http.StatusForbidden {
			t.Fatalf("workspace check %q: status %d body %s, want 403", path, status, raw)
		}
		code, message := r5ErrorCode(t, raw)
		if code != "forbidden" || strings.Contains(message, "/") || strings.ContainsAny(message, "\n\t") || len(message) < 20 {
			t.Fatalf("workspace check %q: code %q message %q", path, code, message)
		}
	}
	for _, path := range []string{sensitive, filepath.Join(sensitive, "child")} {
		status, _, raw := r24GetWorkspace(t, site, path)
		if status != http.StatusForbidden {
			t.Fatalf("workspace check sensitive %q: status %d body %s, want 403", path, status, raw)
		}
		code, message := r5ErrorCode(t, raw)
		if code != "forbidden" || strings.Contains(message, "/") || len(message) < 20 {
			t.Fatalf("workspace check sensitive %q: code %q message %q", path, code, message)
		}
	}
	for _, path := range []string{"relative", filepath.Join(home, "missing"), file} {
		status, _, raw := r24GetWorkspace(t, site, path)
		if status != http.StatusBadRequest {
			t.Fatalf("workspace check %q: status %d body %s, want 400", path, status, raw)
		}
	}
	// GET only: other methods answer the JSON 405.
	resp, raw := w22Do(t, site, http.MethodPost, "/api/fs/workspace", []byte(`{"path":"`+home+`"}`), w22LoopbackOrigin(site), "")
	r5WantError(t, resp.StatusCode, raw, http.StatusMethodNotAllowed, "bad_request")
	// The check never changes anything on disk.
	if after := r24Tree(t, home); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Fatalf("workspace check changed the home tree:\nbefore %v\nafter  %v", before, after)
	}
}

// safeString reads one JSON string value.
func safeString(value any) string {
	text, _ := value.(string)
	return text
}
