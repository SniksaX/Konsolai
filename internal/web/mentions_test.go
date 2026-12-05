package web

import (
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// GET /api/files/mentions lists what an @ mention can complete to in a
// workspace: one folder level under the typed prefix, as the terminal menu
// does. The workspace passes the same check as Open folder, and the listed
// folder never leaves it (no "..", no absolute prefix, no symlink escape).

type mentionsBody struct {
	Entries []struct {
		Path      string `json:"path"`
		Dir       bool   `json:"dir"`
		Sensitive bool   `json:"sensitive"`
	} `json:"entries"`
	Capped bool `json:"capped"`
}

func (r *r5Site) mentions(workspace, query string) (*http.Response, []byte) {
	r.t.Helper()
	path := "/api/files/mentions?project=" + pathQuery(r.openProject(workspace)) + "&q=" + pathQuery(query)
	return r.r5Do(http.MethodGet, path, nil, false)
}

func (r *r5Site) mentionPaths(workspace, query string) []string {
	r.t.Helper()
	resp, raw := r.mentions(workspace, query)
	if resp.StatusCode != http.StatusOK {
		r.t.Fatalf("mentions %q: %d %s", query, resp.StatusCode, raw)
	}
	var body mentionsBody
	r5Decode(r.t, raw, &body)
	out := []string{}
	for _, entry := range body.Entries {
		out = append(out, entry.Path)
	}
	return out
}

func TestMentionsListTheWorkspaceUnderThePrefix(t *testing.T) {
	home := r5Home(t)
	work := r5MustMkdir(t, filepath.Join(home, "work"))
	for _, rel := range []string{"src/db.ts", "src/app.ts", "README.md"} {
		path := filepath.Join(work, filepath.FromSlash(rel))
		r5MustMkdir(t, filepath.Dir(path))
		if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	site := r5Start(t, Options{})
	if got, want := site.mentionPaths(work, ""), []string{"src/", "README.md"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("root entries %v, want %v", got, want)
	}
	if got, want := site.mentionPaths(work, "src/"), []string{"src/app.ts", "src/db.ts"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("src/ entries %v, want %v", got, want)
	}
	if got := site.mentionPaths(work, "nothing"); len(got) != 0 {
		t.Fatalf("no match lists nothing: %v", got)
	}
}

func TestMentionsStayInsideTheWorkspace(t *testing.T) {
	home := r5Home(t)
	work := r5MustMkdir(t, filepath.Join(home, "work"))
	outside := r5MustMkdir(t, filepath.Join(home, "outside"))
	if err := os.Symlink(outside, filepath.Join(work, "escape")); err != nil {
		t.Fatal(err)
	}
	site := r5Start(t, Options{})
	for _, query := range []string{"../", "../outside/", "/etc/", "src/../../", "escape/"} {
		resp, raw := site.mentions(work, query)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("query %q: %d %s, want 400", query, resp.StatusCode, raw)
		}
	}
	// The workspace itself passes the Open folder check.
	for _, workspace := range []string{"", "relative/path", filepath.Join(home, "missing")} {
		if resp, raw := site.mentions(workspace, ""); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("workspace %q: %d %s, want 400", workspace, resp.StatusCode, raw)
		}
	}
	if _, err := os.Lstat("/etc"); err == nil {
		if resp, raw := site.mentions("/etc", ""); resp.StatusCode != http.StatusForbidden {
			t.Fatalf("system workspace: %d %s, want 403", resp.StatusCode, raw)
		}
	}
	if resp, raw := site.r5Do(http.MethodPost, "/api/files/mentions?workspace="+pathQuery(work), nil, true); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST: %d %s, want 405", resp.StatusCode, raw)
	}
}
