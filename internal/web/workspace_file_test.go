package web

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// GET /api/files/read?workspace=<abs>&path=<rel> opens a file picked with @ in
// the right panel. It is keyed by the workspace, like the mention list, so a
// new session can open a file before it has an id. The confinement is the
// session file route's: relative only, symlinks resolved, never outside the
// workspace, never .git or a sensitive file, one generic 400.

func (r *r5Site) workspaceFile(workspace, rel string) (*http.Response, []byte) {
	r.t.Helper()
	path := "/api/files/read?workspace=" + pathQuery(workspace) + "&path=" + pathQuery(rel)
	return r.r5Do(http.MethodGet, path, nil, false)
}

func TestWorkspaceFileReadsAFileInTheWorkspace(t *testing.T) {
	home := r5Home(t)
	work := r5MustMkdir(t, filepath.Join(home, "work"))
	r5MustMkdir(t, filepath.Join(work, "src"))
	if err := os.WriteFile(filepath.Join(work, "src", "db.ts"), []byte("export const db = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	site := r5Start(t, Options{})
	resp, raw := site.workspaceFile(work, "src/db.ts")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("read: %d %s", resp.StatusCode, raw)
	}
	var body fileReadJSON
	r5Decode(t, raw, &body)
	if body.Path != "src/db.ts" || body.Text != "export const db = 1;\n" || body.Binary || body.Truncated {
		t.Fatalf("payload %+v", body)
	}
}

func TestWorkspaceFileStaysInsideTheWorkspace(t *testing.T) {
	home := r5Home(t)
	work := r5MustMkdir(t, filepath.Join(home, "work"))
	outside := r5MustMkdir(t, filepath.Join(home, "outside"))
	if err := os.WriteFile(filepath.Join(outside, "notes.txt"), []byte("out\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "notes.txt"), filepath.Join(work, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	r5MustMkdir(t, filepath.Join(work, ".git"))
	for name, text := range map[string]string{".env": "K=v\n", ".git/config": "[core]\n"} {
		if err := os.WriteFile(filepath.Join(work, filepath.FromSlash(name)), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	site := r5Start(t, Options{})
	for _, rel := range []string{"../outside/notes.txt", "escape.txt", filepath.Join(outside, "notes.txt"), ".env", ".git/config", "missing.ts", ""} {
		resp, raw := site.workspaceFile(work, rel)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("path %q: %d %s, want 400", rel, resp.StatusCode, raw)
		}
	}
	// The workspace itself passes the Open folder check.
	if resp, raw := site.workspaceFile("relative/dir", "a.ts"); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("relative workspace: %d %s, want 400", resp.StatusCode, raw)
	}
	if resp, raw := site.r5Do(http.MethodPost, "/api/files/read?workspace="+pathQuery(work)+"&path=a.ts", nil, true); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST: %d %s, want 405", resp.StatusCode, raw)
	}
}
