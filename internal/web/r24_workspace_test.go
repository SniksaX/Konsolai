package web

// WEB-24 Track T: workspace-open safety (F2/F3) for the two routes that consume
// it: GET /api/fs/workspace (routes as Track B merges) and POST /api/turns with
// a "workspace". The turn-route checks that already hold at the current dev tip
// (invalid path, session mismatch, an allowed $HOME//tmp workspace persisted on
// the session row) run now; the plain "system location" reason skips until
// Track B's wider confinement merges, watched through the file browser (/etc
// becomes listable in the same change).
//
// $HOME and $KONSOLAI_CONFIG are throwaway test paths.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// r24WorkspaceSite builds one authenticated server with a turn stub that ends
// immediately: the route validation runs before the stub, so refused workspaces
// never start a turn and accepted ones finish at once.
func r24WorkspaceSite(t *testing.T) (*r5Site, string) {
	t.Helper()
	home := r5Home(t)
	cwd := r5MustMkdir(t, filepath.Join(home, "project"))
	startTurn := func(ctx context.Context, req TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
		sink.Emit(event.TurnStarted{Session: req.SessionID})
		return turn.Result{ExitCode: 0}
	}
	site := r5Start(t, Options{
		Sessions:  session.NewMemory(session.MemoryOptions{}),
		CWD:       cwd,
		Profile:   "r24-workspace",
		History:   "not-saved",
		Approval:  "ask",
		Models:    []Model{{Name: "main", Model: "test"}},
		StartTurn: startTurn,
		LogWriter: io.Discard,
	})
	return site, home
}

// r24PostTurn POSTs one turn body with the loopback Origin and returns the
// status, decoded body and raw bytes.
func r24PostTurn(t *testing.T, site *r5Site, body string) (int, map[string]any, []byte) {
	t.Helper()
	resp, raw := w22Do(t, site, http.MethodPost, "/api/turns", []byte(body), w22LoopbackOrigin(site), "")
	var decoded map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &decoded)
	}
	return resp.StatusCode, decoded, raw
}

// r24DrainTurn waits for one accepted turn stream to close and for the active
// turn list to become empty, bounded by a deadline rather than a fixed sleep.
func r24DrainTurn(t *testing.T, site *r5Site, turnID string) {
	t.Helper()
	resp, raw := w22Do(t, site, http.MethodGet, "/events?turn="+urlQuery(turnID), nil, "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("drain turn %s: status %d body %s", turnID, resp.StatusCode, raw)
	}
	if !strings.Contains(string(raw), "stream_closed") {
		t.Fatalf("drain turn %s: stream did not close: %s", turnID, raw)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, turnsRaw := w22Do(t, site, http.MethodGet, "/api/turns/active", nil, "", "")
		var active struct {
			Turns []json.RawMessage `json:"turns"`
		}
		if err := json.Unmarshal(turnsRaw, &active); err != nil {
			t.Fatalf("active turns: %v (%s)", err, turnsRaw)
		}
		if len(active.Turns) == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("turn %s never left the active list", turnID)
}

// TestR24TurnWorkspaceRejectsInvalidAndMismatch pins the workspace rules that
// hold today: a relative or missing workspace is a 400, a workspace that
// differs from the session's stored cwd is the documented 400, and an allowed
// $HOME//tmp workspace is persisted as the session cwd.
func TestR24TurnWorkspaceRejectsInvalidAndMismatch(t *testing.T) {
	site, home := r24WorkspaceSite(t)
	workspaceA := r5MustMkdir(t, filepath.Join(home, "workspace-a"))
	workspaceB := r5MustMkdir(t, filepath.Join(home, "workspace-b"))

	for _, body := range []string{
		`{"text":"hello","workspace":"relative/path"}`,
		`{"text":"hello","workspace":"` + filepath.Join(home, "missing") + `"}`,
		`{"text":"hello","workspace":"` + filepath.Join(workspaceA, "file.txt") + `"}`,
	} {
		status, _, raw := r24PostTurn(t, site, body)
		if status != http.StatusBadRequest {
			t.Fatalf("workspace body %s: status %d body %s, want 400", body, status, raw)
		}
	}

	// The first turn creates a session in workspace A.
	status, created, raw := r24PostTurn(t, site, `{"text":"first","workspace":"`+workspaceA+`"}`)
	if status != http.StatusCreated {
		t.Fatalf("create turn in workspace: status %d body %s", status, raw)
	}
	turnID, _ := created["turn_id"].(string)
	sessionID, _ := created["session_id"].(string)
	if turnID == "" || sessionID == "" {
		t.Fatalf("turn ids missing in %s", raw)
	}
	r24DrainTurn(t, site, turnID)

	stored, err := site.srv.opts.Sessions.SessionByID(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("stored session: %v", err)
	}
	if filepath.Clean(stored.CWD) != filepath.Clean(workspaceA) {
		t.Fatalf("session cwd %q, want the requested workspace %q", stored.CWD, workspaceA)
	}

	// A second turn that names a different workspace for the stored session is
	// the contract 400, and starts nothing.
	resp, body := w22Do(t, site, http.MethodPost, "/api/turns",
		[]byte(`{"text":"second","session_id":"`+sessionID+`","workspace":"`+workspaceB+`"}`),
		w22LoopbackOrigin(site), "")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("workspace mismatch: status %d body %s, want 400", resp.StatusCode, body)
	}
	if code, message := r5ErrorCode(t, body); code != "bad_request" || message != "workspace does not match the session" {
		t.Fatalf("workspace mismatch error %q %q", code, message)
	}
}

// TestR24TurnWorkspaceSystemFolderRefusedSkip pins F3 on the turn route: a
// system folder is refused with the plain path-free reason, exactly like the
// workspace check the picker uses. It skips while Track B's wider confinement
// has not merged (the file browser still refuses /etc).
func TestR24TurnWorkspaceSystemFolderRefusedSkip(t *testing.T) {
	site, _ := r24WorkspaceSite(t)
	if !r24FSWidened(t, site) {
		t.Skip("Track B's wider filesystem confinement has not merged yet (GET /api/fs/list still refuses /etc)")
	}
	for _, workspace := range []string{"/", "/etc", "/etc/ssl", "/usr"} {
		status, _, raw := r24PostTurn(t, site, `{"text":"hello","workspace":"`+workspace+`"}`)
		if status != http.StatusForbidden {
			t.Fatalf("workspace %q: status %d body %s, want 403", workspace, status, raw)
		}
		code, message := r5ErrorCode(t, raw)
		if code != "forbidden" {
			t.Fatalf("workspace %q: error code %q body %s", workspace, code, raw)
		}
		if strings.Contains(message, "/") || strings.ContainsAny(message, "\n\t") {
			t.Fatalf("workspace %q refusal leaks a path: %q", workspace, message)
		}
		if message == "path is not allowed" || len(message) < 20 {
			t.Fatalf("workspace %q refusal is not the plain reason: %q", workspace, message)
		}
	}
}

// TestR24FSWorkspaceRouteSkip pins GET /api/fs/workspace once Track B merges:
// the picker check allows $HOME and /tmp, refuses every system root and
// descendant (and the sensitive directories) with the plain reason, answers
// 400 for invalid paths, 405 JSON for other methods and never changes anything.
func TestR24FSWorkspaceRouteSkip(t *testing.T) {
	site, home := r24WorkspaceSite(t)
	resp, raw := w22Do(t, site, http.MethodGet, "/api/fs/workspace?path="+urlQuery(home), nil, "", "")
	if resp.StatusCode == http.StatusNotFound {
		t.Skip("GET /api/fs/workspace has not merged yet (Track B)")
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("workspace check home: status %d body %s", resp.StatusCode, raw)
	}
	var allowed struct {
		Path    string `json:"path"`
		Allowed bool   `json:"allowed"`
	}
	r5Decode(t, raw, &allowed)
	if !allowed.Allowed || filepath.Clean(allowed.Path) != filepath.Clean(home) {
		t.Fatalf("workspace check home: %+v, want allowed and the resolved home", allowed)
	}
	if status, body, raw := r24GetWorkspace(t, site, "/tmp"); status != http.StatusOK || !body.Allowed {
		t.Fatalf("workspace check /tmp: status %d body %s", status, raw)
	}
	for _, path := range []string{"/", "/etc", "/etc/ssl", "/usr", filepath.Join(home, ".ssh")} {
		status, _, raw := r24GetWorkspace(t, site, path)
		if status != http.StatusForbidden {
			t.Fatalf("workspace check %q: status %d body %s, want 403", path, status, raw)
		}
		code, message := r5ErrorCode(t, raw)
		if code != "forbidden" || strings.Contains(message, "/") || len(message) < 20 {
			t.Fatalf("workspace check %q: code %q message %q", path, code, message)
		}
	}
	for _, path := range []string{"relative", filepath.Join(home, "missing")} {
		status, _, raw := r24GetWorkspace(t, site, path)
		if status != http.StatusBadRequest {
			t.Fatalf("workspace check %q: status %d body %s, want 400", path, status, raw)
		}
	}
	// GET only: other methods answer the JSON 405.
	resp, raw = w22Do(t, site, http.MethodPost, "/api/fs/workspace", []byte(`{"path":"`+home+`"}`), w22LoopbackOrigin(site), "")
	r5WantError(t, resp.StatusCode, raw, http.StatusMethodNotAllowed, "bad_request")
}

// r24GetWorkspace calls GET /api/fs/workspace and decodes one allowed answer.
func r24GetWorkspace(t *testing.T, site *r5Site, path string) (int, struct {
	Path    string `json:"path"`
	Allowed bool   `json:"allowed"`
}, []byte) {
	t.Helper()
	var body struct {
		Path    string `json:"path"`
		Allowed bool   `json:"allowed"`
	}
	resp, raw := w22Do(t, site, http.MethodGet, "/api/fs/workspace?path="+urlQuery(path), nil, "", "")
	if resp.StatusCode == http.StatusOK {
		r5Decode(t, raw, &body)
	}
	return resp.StatusCode, body, raw
}
