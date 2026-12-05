package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The folder behind GET /api/files/mentions and GET /api/files/read is never a
// path from the request. It is a project the server itself knows (its own
// folder, a folder with a session in this profile, a folder the user opened
// with POST /api/workspaces/open), looked up by an opaque id. Anything else is
// refused with one generic error, and the answer never says whether the folder
// exists.

type openedProject struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Name string `json:"name"`
}

// openProject registers a folder the way the Open folder dialog does and
// returns its id.
func (r *r5Site) openProject(path string) string {
	r.t.Helper()
	body, _ := json.Marshal(map[string]string{"path": path})
	resp, raw := r.r5Do(http.MethodPost, "/api/workspaces/open", body, true)
	if resp.StatusCode != http.StatusOK {
		r.t.Fatalf("open %q: %d %s", path, resp.StatusCode, raw)
	}
	var got openedProject
	r5Decode(r.t, raw, &got)
	if got.ID == "" {
		r.t.Fatalf("open %q: no id in %s", path, raw)
	}
	return got.ID
}

// byID asks both routes for a project id exactly as given.
func (r *r5Site) byID(id string) (mentions, read *http.Response, bodies [2]string) {
	r.t.Helper()
	m, mraw := r.r5Do(http.MethodGet, "/api/files/mentions?project="+pathQuery(id)+"&q=", nil, false)
	f, fraw := r.r5Do(http.MethodGet, "/api/files/read?project="+pathQuery(id)+"&path=a.ts", nil, false)
	return m, f, [2]string{string(mraw), string(fraw)}
}

func TestProjectRoutesRefuseARawPath(t *testing.T) {
	home := r5Home(t)
	work := r5MustMkdir(t, filepath.Join(home, "work"))
	if err := os.WriteFile(filepath.Join(work, "a.ts"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	site := r5Start(t, Options{})
	site.openProject(work) // registered, and still not reachable by its path
	for _, route := range []string{
		"/api/files/mentions?workspace=" + pathQuery(work) + "&q=",
		"/api/files/mentions?project=" + pathQuery(work) + "&q=",
		"/api/files/read?workspace=" + pathQuery(work) + "&path=a.ts",
		"/api/files/read?project=" + pathQuery(work) + "&path=a.ts",
	} {
		resp, raw := site.r5Do(http.MethodGet, route, nil, false)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: %d %s, want 400", route, resp.StatusCode, raw)
		}
	}
}

func TestProjectRoutesRefuseAFolderThatIsNotRegistered(t *testing.T) {
	home := r5Home(t)
	work := r5MustMkdir(t, filepath.Join(home, "work"))
	unreg := r5MustMkdir(t, filepath.Join(home, "unreg"))
	if err := os.WriteFile(filepath.Join(unreg, "a.ts"), []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A symlink to the unregistered folder, and a "../" route to it.
	link := filepath.Join(home, "link")
	if err := os.Symlink(unreg, link); err != nil {
		t.Fatal(err)
	}
	site := r5Start(t, Options{})
	site.openProject(work)

	_, _, want := site.byID("w0000000000000000")
	for name, id := range map[string]string{
		"its real id":             workspaceID(unreg),
		"the id of a symlink":     workspaceID(link),
		"the id of a ../ route":   workspaceID(filepath.Join(work, "..", "unreg")),
		"an unknown id":           "w0000000000000000",
		"a climb":                 "../unreg",
		"a registered id climbed": site.openProject(work) + "/../../unreg",
		"an empty id":             "",
		"a path":                  unreg,
	} {
		m, f, got := site.byID(id)
		if m.StatusCode != http.StatusBadRequest || f.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: mentions %d, read %d, want 400 both", name, m.StatusCode, f.StatusCode)
		}
		// One generic error: nothing tells a missing folder from a refused one.
		if got != want {
			t.Fatalf("%s: answers differ from the unknown-id answers:\n%q\n%q", name, got, want)
		}
		if strings.Contains(got[0]+got[1], "unreg") || strings.Contains(got[0]+got[1], home) {
			t.Fatalf("%s: the refusal names a path: %v", name, got)
		}
	}
}

func TestProjectRoutesDoNotFollowARegisteredFolderSwappedForASymlink(t *testing.T) {
	home := r5Home(t)
	work := r5MustMkdir(t, filepath.Join(home, "work"))
	unreg := r5MustMkdir(t, filepath.Join(home, "unreg"))
	if err := os.WriteFile(filepath.Join(unreg, "a.ts"), []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	site := r5Start(t, Options{})
	id := site.openProject(work)
	if m, _, _ := site.byID(id); m.StatusCode != http.StatusOK {
		t.Fatalf("registered folder: %d, want 200", m.StatusCode)
	}
	// The registered folder is replaced by a link to a folder nobody registered.
	if err := os.RemoveAll(work); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(unreg, work); err != nil {
		t.Fatal(err)
	}
	m, f, _ := site.byID(id)
	if m.StatusCode != http.StatusBadRequest || f.StatusCode != http.StatusBadRequest {
		t.Fatalf("swapped folder: mentions %d, read %d, want 400 both", m.StatusCode, f.StatusCode)
	}
}

func TestOpenedAndListedProjectsAreReachable(t *testing.T) {
	home := r5Home(t)
	work := r5MustMkdir(t, filepath.Join(home, "work"))
	cwd := r5MustMkdir(t, filepath.Join(home, "launch"))
	site := r5Start(t, Options{CWD: cwd})
	// The server's own folder is listed with an id and is a project.
	resp, raw := site.r5Do(http.MethodGet, "/api/workspaces", nil, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("workspaces: %d %s", resp.StatusCode, raw)
	}
	var list struct {
		Workspaces []struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		} `json:"workspaces"`
	}
	r5Decode(t, raw, &list)
	listed := ""
	for _, row := range list.Workspaces {
		if row.Path == cwd {
			listed = row.ID
		}
	}
	if listed == "" || listed != workspaceID(cwd) {
		t.Fatalf("launch folder id %q in %s", listed, raw)
	}
	if m, _, _ := site.byID(listed); m.StatusCode != http.StatusOK {
		t.Fatalf("listed project: %d, want 200", m.StatusCode)
	}
	// An opened folder answers its id, name and path, and is a project after.
	body, _ := json.Marshal(map[string]string{"path": work})
	resp, raw = site.r5Do(http.MethodPost, "/api/workspaces/open", body, true)
	var got openedProject
	r5Decode(t, raw, &got)
	if resp.StatusCode != http.StatusOK || got.Name != "work" || got.Path != work || got.ID != workspaceID(work) {
		t.Fatalf("open: %d %s", resp.StatusCode, raw)
	}
	if m, _, _ := site.byID(got.ID); m.StatusCode != http.StatusOK {
		t.Fatalf("opened project: %d, want 200", m.StatusCode)
	}
}

func TestOpenWorkspaceRefusesWhatOpenFolderRefuses(t *testing.T) {
	home := r5Home(t)
	site := r5Start(t, Options{})
	for name, path := range map[string]string{"a system folder": "/etc", "a relative path": "work", "nothing": "", "a missing folder": filepath.Join(home, "missing")} {
		body, _ := json.Marshal(map[string]string{"path": path})
		resp, raw := site.r5Do(http.MethodPost, "/api/workspaces/open", body, true)
		if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s: %d %s, want 400 or 403", name, resp.StatusCode, raw)
		}
	}
	if resp, raw := site.r5Do(http.MethodGet, "/api/workspaces/open", nil, false); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %d %s, want 405", resp.StatusCode, raw)
	}
	body, _ := json.Marshal(map[string]string{"path": home})
	if resp, raw := site.r5Do(http.MethodPost, "/api/workspaces/open", body, false); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("no Origin: %d %s, want 403", resp.StatusCode, raw)
	}
}
