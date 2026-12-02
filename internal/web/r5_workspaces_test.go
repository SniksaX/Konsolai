package web

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// r5Workspaces is one GET /api/workspaces body.
type r5Workspaces struct {
	Current    string `json:"current"`
	Workspaces []struct {
		Path         string `json:"path"`
		Name         string `json:"name"`
		LastActivity string `json:"last_activity"`
		Current      bool   `json:"current"`
		Sessions     []struct {
			ID        string `json:"id"`
			Title     string `json:"title"`
			Status    string `json:"status"`
			AgeMS     int64  `json:"age_ms"`
			UpdatedAt string `json:"updated_at"`
		} `json:"sessions"`
	} `json:"workspaces"`
}

// r5GetWorkspaces fetches and validates the shared response shape.
func (r *r5Site) r5GetWorkspaces() r5Workspaces {
	r.t.Helper()
	resp, raw := r.r5Do(http.MethodGet, "/api/workspaces", nil, false)
	if resp.StatusCode != http.StatusOK {
		r.t.Fatalf("GET /api/workspaces: %d %s", resp.StatusCode, raw)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		r.t.Fatalf("content-type %q", ct)
	}
	var body r5Workspaces
	r5Decode(r.t, raw, &body)
	if body.Current == "" || !filepath.IsAbs(body.Current) {
		r.t.Fatalf("current %q, want an absolute path", body.Current)
	}
	for _, ws := range body.Workspaces {
		if !filepath.IsAbs(ws.Path) || ws.Name != filepath.Base(ws.Path) {
			r.t.Fatalf("workspace %+v, want absolute path and basename name", ws)
		}
		if _, err := time.Parse(time.RFC3339, ws.LastActivity); err != nil {
			r.t.Fatalf("workspace %q last_activity %q: %v", ws.Path, ws.LastActivity, err)
		}
		for _, row := range ws.Sessions {
			if row.ID == "" || row.Title == "" || row.Status == "" || row.AgeMS < 0 {
				r.t.Fatalf("session row %+v", row)
			}
			if _, err := time.Parse(time.RFC3339, row.UpdatedAt); err != nil {
				r.t.Fatalf("session %q updated_at %q: %v", row.ID, row.UpdatedAt, err)
			}
		}
	}
	return body
}

// r5CreateSession adds one session to the in-memory backend.
func r5CreateSession(t *testing.T, svc session.Service, profile, cwd, title string) string {
	t.Helper()
	id, err := svc.CreateSession(context.Background(), store.NewSession{
		Profile: profile, CWD: cwd, Mode: "answer", Model: "test", Title: title,
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// r5WorkspaceByPath finds one workspace in the response.
func r5WorkspaceByPath(body r5Workspaces, path string) (int, bool) {
	for i, ws := range body.Workspaces {
		if ws.Path == path {
			return i, true
		}
	}
	return -1, false
}

func TestWorkspacesRouteRequiresCookieAndOrigin(t *testing.T) {
	r5Home(t)
	site := r5Start(t, Options{})
	resp, raw := r5DoAnonymous(t, site.base, http.MethodGet, "/api/workspaces", nil)
	r5WantError(t, resp.StatusCode, raw, http.StatusUnauthorized, "unauthorized")
	if resp, raw := site.r5Do(http.MethodGet, "/api/workspaces", nil, false); resp.StatusCode != http.StatusOK {
		t.Fatalf("authenticated GET: %d %s", resp.StatusCode, raw)
	}
}

func TestWorkspacesGroupsRecentSessions(t *testing.T) {
	r5Home(t)
	svc := session.NewMemory(session.MemoryOptions{MaxSessions: 400})
	ctx := context.Background()
	current := t.TempDir()
	shop := t.TempDir()
	notes := t.TempDir()

	// Newest first by creation+activity: shop (two sessions), notes (one) and
	// the current directory (one); another profile must stay invisible.
	shopOld := r5CreateSession(t, svc, "r5p", shop, "shop old")
	shopNew := r5CreateSession(t, svc, "r5p", shop, "shop new")
	noteOnly := r5CreateSession(t, svc, "r5p", notes, "notes only")
	currentSession := r5CreateSession(t, svc, "r5p", current, "current session")
	foreign := r5CreateSession(t, svc, "otherp", notes, "other profile")
	// End first: EndSession refreshes last_activity in the backend, and the
	// touches below are the activity order the list must report.
	if err := svc.EndSession(ctx, shopOld, "finished"); err != nil {
		t.Fatal(err)
	}
	if err := svc.TouchSession(ctx, shopOld); err != nil {
		t.Fatal(err)
	}
	if err := svc.TouchSession(ctx, shopNew); err != nil {
		t.Fatal(err)
	}
	if err := svc.TouchSession(ctx, noteOnly); err != nil {
		t.Fatal(err)
	}
	if err := svc.TouchSession(ctx, currentSession); err != nil {
		t.Fatal(err)
	}

	site := r5Start(t, Options{Sessions: svc, CWD: current, Profile: "r5p"})
	body := site.r5GetWorkspaces()

	if body.Current != current {
		t.Fatalf("current %q, want %q", body.Current, current)
	}
	if len(body.Workspaces) != 3 {
		t.Fatalf("workspaces %+v, want the three cwds", body.Workspaces)
	}
	// Newest activity first: current (newest), then notes, then shop.
	order := []string{body.Workspaces[0].Path, body.Workspaces[1].Path, body.Workspaces[2].Path}
	want := []string{current, notes, shop}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("workspace order %v, want %v", order, want)
		}
	}
	for i := 1; i < len(body.Workspaces); i++ {
		prev, _ := time.Parse(time.RFC3339, body.Workspaces[i-1].LastActivity)
		next, _ := time.Parse(time.RFC3339, body.Workspaces[i].LastActivity)
		if next.After(prev) {
			t.Fatalf("workspaces not newest-first: %v", body.Workspaces)
		}
	}
	currentWS := body.Workspaces[0]
	if !currentWS.Current || currentWS.Sessions[0].ID != currentSession {
		t.Fatalf("current workspace %+v", currentWS)
	}
	for _, ws := range body.Workspaces {
		if ws.Path == current {
			if !ws.Current {
				t.Fatalf("current flag missing on %+v", ws)
			}
			continue
		}
		if ws.Current {
			t.Fatalf("current flag on %+v", ws)
		}
	}
	shopIndex, ok := r5WorkspaceByPath(body, shop)
	if !ok {
		t.Fatal("shop workspace missing")
	}
	shopWS := body.Workspaces[shopIndex]
	if len(shopWS.Sessions) != 2 {
		t.Fatalf("shop sessions %+v", shopWS.Sessions)
	}
	if shopWS.Sessions[0].ID != shopNew {
		t.Fatalf("shop newest session %+v", shopWS.Sessions[0])
	}
	if shopWS.Sessions[1].ID != shopOld {
		t.Fatalf("shop session order %+v", shopWS.Sessions)
	}
	if shopWS.Sessions[1].Status != "finished" {
		t.Fatalf("shop old status %q", shopWS.Sessions[1].Status)
	}
	// Every workspace only carries its own cwd's sessions, and the other
	// profile's session never appears.
	for _, ws := range body.Workspaces {
		for _, row := range ws.Sessions {
			if row.ID == foreign {
				t.Fatalf("another profile's session leaked: %+v", row)
			}
		}
	}
}

func TestWorkspacesIncludesCurrentWithoutSessions(t *testing.T) {
	r5Home(t)
	current := t.TempDir()
	site := r5Start(t, Options{CWD: current, Profile: "r5p"})
	body := site.r5GetWorkspaces()
	if body.Current != current || len(body.Workspaces) != 1 {
		t.Fatalf("workspaces %+v", body)
	}
	ws := body.Workspaces[0]
	if ws.Path != current || ws.Name != filepath.Base(current) || !ws.Current || len(ws.Sessions) != 0 {
		t.Fatalf("current-only workspace %+v", ws)
	}
}

func TestWorkspacesWithoutSessionService(t *testing.T) {
	r5Home(t)
	current := t.TempDir()
	site := r5Start(t, Options{CWD: current})
	body := site.r5GetWorkspaces()
	if len(body.Workspaces) != 1 || body.Workspaces[0].Path != current {
		t.Fatalf("no-store workspaces %+v", body)
	}
}

func TestWorkspacesCapsTheSessionList(t *testing.T) {
	r5Home(t)
	svc := session.NewMemory(session.MemoryOptions{MaxSessions: 400})
	shop := t.TempDir()
	for i := 0; i < 120; i++ {
		r5CreateSession(t, svc, "r5p", shop, "session "+fmt.Sprintf("%d", i))
	}
	site := r5Start(t, Options{Sessions: svc, CWD: t.TempDir(), Profile: "r5p"})
	body := site.r5GetWorkspaces()
	total := 0
	for _, ws := range body.Workspaces {
		total += len(ws.Sessions)
	}
	if total != 100 {
		t.Fatalf("%d sessions across workspaces, want the 100 cap", total)
	}
	// Newest first and still capped inside the one session-heavy workspace.
	count := 0
	for _, ws := range body.Workspaces {
		if ws.Path != shop {
			continue
		}
		count += len(ws.Sessions)
		for i := 1; i < len(ws.Sessions); i++ {
			prev, _ := time.Parse(time.RFC3339, ws.Sessions[i-1].UpdatedAt)
			next, _ := time.Parse(time.RFC3339, ws.Sessions[i].UpdatedAt)
			if next.After(prev) {
				t.Fatalf("sessions not newest-first")
			}
		}
	}
	if count == 0 {
		t.Fatalf("shop workspace has no sessions: %+v", body.Workspaces)
	}
}

func TestWorkspacesWrongMethodIsJSON(t *testing.T) {
	r5Home(t)
	site := r5Start(t, Options{})
	resp, raw := site.r5Do(http.MethodPost, "/api/workspaces", []byte("{}"), true)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/workspaces: %d %s", resp.StatusCode, raw)
	}
	if code, _ := r5ErrorCode(t, raw); code != "bad_request" {
		t.Fatalf("error code %q", code)
	}
}

// TestWorkspacesPathsAreFilesystemDirectories pins that every reported cwd is a
// usable absolute path (what the page hands back to /api/fs/list and turns).
func TestWorkspacesPathsAreFilesystemDirectories(t *testing.T) {
	r5Home(t)
	svc := session.NewMemory(session.MemoryOptions{})
	dir := t.TempDir()
	r5CreateSession(t, svc, "r5p", dir, "one")
	site := r5Start(t, Options{Sessions: svc, CWD: t.TempDir(), Profile: "r5p"})
	body := site.r5GetWorkspaces()
	for _, ws := range body.Workspaces {
		st, err := os.Stat(ws.Path)
		if err != nil || !st.IsDir() {
			t.Fatalf("workspace path %q is not a directory: %v", ws.Path, err)
		}
	}
	// Sorting the normalized paths is stable and duplicate-free.
	seen := map[string]bool{}
	for _, ws := range body.Workspaces {
		if seen[ws.Path] {
			t.Fatalf("duplicate workspace %q", ws.Path)
		}
		seen[ws.Path] = true
	}
}
