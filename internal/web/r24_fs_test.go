package web

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// WEB-24 F2/F3 route tests: GET /api/fs/list browses any readable directory
// (root included) while the sensitive trees stay refused, and GET
// /api/fs/workspace answers whether a folder may be opened as a workspace with
// a plain-word refusal for system and protected locations. They reuse the R5
// throwaway-HOME site helpers, so no test touches the real home or config.

const (
	r24SystemMessage    = "That folder is a system location; the agent could not safely write there. Pick a folder under your home or a project directory."
	r24SensitiveMessage = "That folder is protected: it holds credentials or private data, so the agent cannot use it as a workspace."
)

// r24ReadAll reads and closes one response body.
func r24ReadAll(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// r24WorkspaceBody is one GET /api/fs/workspace answer.
type r24WorkspaceBody struct {
	Path    string `json:"path"`
	Allowed bool   `json:"allowed"`
}

// r24Workspace performs one workspace check with the browser cookie.
func (r *r5Site) r24Workspace(target string) (*http.Response, []byte) {
	r.t.Helper()
	path := "/api/fs/workspace"
	if target != "" {
		path += "?path=" + pathQuery(target)
	}
	return r.r5Do(http.MethodGet, path, nil, false)
}

// r24WorkspaceOK performs one accepted workspace check.
func (r *r5Site) r24WorkspaceOK(target string) r24WorkspaceBody {
	r.t.Helper()
	resp, raw := r.r24Workspace(target)
	if resp.StatusCode != http.StatusOK {
		r.t.Fatalf("GET /api/fs/workspace %q: %d %s", target, resp.StatusCode, raw)
	}
	var body r24WorkspaceBody
	r5Decode(r.t, raw, &body)
	if !body.Allowed {
		r.t.Fatalf("workspace %q not allowed: %+v", target, body)
	}
	return body
}

// r24ListNames returns the entry names of one listing.
func (r *r5Site) r24ListNames(query string) []string {
	r.t.Helper()
	body := r.r5ListOK(query)
	names := make([]string, 0, len(body.Entries))
	for _, entry := range body.Entries {
		names = append(names, entry.Name)
	}
	return names
}

func containsName(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}

// TestR24ListBrowsesAnyReadableDirectory is F2: the listing is no longer
// confined to $HOME and /tmp, so the root and normal system directories open,
// while the default stays $HOME.
func TestR24ListBrowsesAnyReadableDirectory(t *testing.T) {
	home := r5Home(t)
	r5MustMkdir(t, filepath.Join(home, "project"))
	site := r5Start(t, Options{})

	// Default: the throwaway home.
	body := site.r5ListOK("")
	if body.Path != home || len(body.Entries) != 1 || body.Entries[0].Name != "project" {
		t.Fatalf("default listing %+v, want %q with project only", body, home)
	}

	// The root lists (F2 bug: it used to be 403).
	root := site.r5ListOK("path=" + pathQuery("/"))
	if root.Path != "/" {
		t.Fatalf("root listing path %q", root.Path)
	}
	if len(root.Entries) == 0 {
		t.Fatal("root listing is empty")
	}
	names := make([]string, 0, len(root.Entries))
	for _, entry := range root.Entries {
		names = append(names, entry.Name)
		if !strings.HasPrefix(entry.Path, "/") || strings.Contains(entry.Path, "//") {
			t.Fatalf("root entry path %q", entry.Path)
		}
	}
	for _, want := range []string{"etc", "usr", "tmp"} {
		if !containsName(names, want) {
			t.Fatalf("root listing %v misses %q", names, want)
		}
	}

	// Ordinary system directories and /tmp are readable and listed.
	for _, dir := range []string{"/etc", "/usr", "/tmp"} {
		body := site.r5ListOK("path=" + pathQuery(dir))
		if body.Path != dir {
			t.Fatalf("%s listing path %q", dir, body.Path)
		}
		if len(body.Entries) == 0 {
			t.Fatalf("%s listing is empty", dir)
		}
	}

	// A listing carries directory names and paths only: no sizes, contents or
	// metadata keys.
	resp, raw := site.r5List("path=" + pathQuery("/etc"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("listing /etc: %d %s", resp.StatusCode, raw)
	}
	var entries struct {
		Entries []map[string]any `json:"entries"`
	}
	r5Decode(t, raw, &entries)
	for _, entry := range entries.Entries {
		if len(entry) != 2 || entry["name"] == nil || entry["path"] == nil {
			t.Fatalf("listing entry has extra fields: %+v", entry)
		}
	}
}

// TestR24ListSensitiveTreesStayRefused keeps the sensitive names browsable in
// their parent (hidden toggle only) but refuses selecting them or anything
// below them, without naming a path.
func TestR24ListSensitiveTreesStayRefused(t *testing.T) {
	home := r5Home(t)
	sensitive := r5MustMkdir(t, filepath.Join(home, ".ssh"))
	child := r5MustMkdir(t, filepath.Join(sensitive, "inside"))
	site := r5Start(t, Options{})

	// The parent listing shows the name only with hidden=1.
	if names := site.r24ListNames(""); containsName(names, ".ssh") {
		t.Fatalf("default listing leaked .ssh: %v", names)
	}
	if names := site.r24ListNames("hidden=1"); !containsName(names, ".ssh") {
		t.Fatalf("hidden listing misses .ssh: %v", names)
	}
	for _, target := range []string{sensitive, child} {
		resp, raw := site.r5List("path=" + pathQuery(target))
		r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
		if code, message := r5ErrorCode(t, raw); code != "forbidden" || message != "path is not allowed" {
			t.Fatalf("sensitive listing %q: code %q message %q", target, code, message)
		}
	}
}

// TestR24ListResolvesSymlinks: a listing follows the symlink and applies the
// refusal to the resolved target, so a link can never reach a sensitive tree.
func TestR24ListResolvesSymlinks(t *testing.T) {
	home := r5Home(t)
	sensitive := r5MustMkdir(t, filepath.Join(home, ".ssh"))
	r5MustMkdir(t, filepath.Join(home, "real"))
	r5MustMkdir(t, filepath.Join(home, "real", "child"))
	if err := os.Symlink(sensitive, filepath.Join(home, "link-sensitive")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc", filepath.Join(home, "link-etc")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "real"), filepath.Join(home, "link-real")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, "plain.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(home, "link-file")); err != nil {
		t.Fatal(err)
	}
	site := r5Start(t, Options{})

	resp, raw := site.r5List("path=" + pathQuery(filepath.Join(home, "link-sensitive")))
	r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")

	// A link to any readable directory resolves and lists that directory.
	if body := site.r5ListOK("path=" + pathQuery(filepath.Join(home, "link-etc"))); body.Path != "/etc" {
		t.Fatalf("link-etc resolved to %q, want /etc", body.Path)
	}
	body := site.r5ListOK("path=" + pathQuery(filepath.Join(home, "link-real")))
	if body.Path != filepath.Join(home, "real") || len(body.Entries) != 1 || body.Entries[0].Name != "child" {
		t.Fatalf("link-real listing %+v", body)
	}
	// A file or a broken link is not a directory.
	resp, raw = site.r5List("path=" + pathQuery(filepath.Join(home, "link-file")))
	r5WantError(t, resp.StatusCode, raw, http.StatusBadRequest, "bad_request")
	resp, raw = site.r5List("path=" + pathQuery(filepath.Join(home, "broken")))
	r5WantError(t, resp.StatusCode, raw, http.StatusBadRequest, "bad_request")
}

// TestR24WorkspaceRoute is F3: the workspace check accepts normal readable
// folders and refuses system and protected locations with the plain messages.
func TestR24WorkspaceRoute(t *testing.T) {
	home := r5Home(t)
	work := r5MustMkdir(t, filepath.Join(home, "work"))
	inside := r5MustMkdir(t, filepath.Join(work, "inside"))
	tmp := t.TempDir()
	sensitive := r5MustMkdir(t, filepath.Join(home, ".ssh"))
	sensitiveChild := r5MustMkdir(t, filepath.Join(sensitive, "child"))
	if err := os.Symlink(work, filepath.Join(home, "link-work")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sensitive, filepath.Join(home, "link-sensitive")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, "plain.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	notWritable := t.TempDir()
	if err := os.Chmod(notWritable, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(notWritable, 0o700) })
	site := r5Start(t, Options{})

	// Accepted: a project folder under home, home itself, /tmp and a symlink.
	for _, target := range []string{work, inside, home, tmp} {
		body := site.r24WorkspaceOK(target)
		if body.Path != filepath.Clean(target) {
			t.Fatalf("workspace %q resolved to %q", target, body.Path)
		}
	}
	if body := site.r24WorkspaceOK(filepath.Join(home, "link-work")); body.Path != work {
		t.Fatalf("workspace symlink resolved to %q, want %q", body.Path, work)
	}

	// Refused system roots and their descendants, with the plain message. A
	// root that does not exist on this host would be a 400 invalid path, so
	// only the present ones are exercised.
	for _, target := range []string{"/", "/etc", "/usr", "/bin", "/lib", "/boot", "/dev", "/proc", "/sys", "/run", "/var", "/root", "/opt", "/srv", "/etc/ssl", "/usr/bin"} {
		if _, err := os.Lstat(target); err != nil {
			continue
		}
		resp, raw := site.r24Workspace(target)
		r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
		if _, message := r5ErrorCode(t, raw); message != r24SystemMessage {
			t.Fatalf("workspace %q message %q, want the system message", target, message)
		}
	}

	// Refused sensitive locations and their descendants, with the sensitive
	// message, including through a symlink.
	for _, target := range []string{sensitive, sensitiveChild, filepath.Join(home, "link-sensitive")} {
		resp, raw := site.r24Workspace(target)
		r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
		if _, message := r5ErrorCode(t, raw); message != r24SensitiveMessage {
			t.Fatalf("workspace %q message %q, want the sensitive message", target, message)
		}
	}

	// 400 invalid path for relative, missing, file, non-writable and absent
	// query values.
	for _, target := range []string{"relative/dir", filepath.Join(home, "absent"), file, notWritable} {
		resp, raw := site.r24Workspace(target)
		r5WantError(t, resp.StatusCode, raw, http.StatusBadRequest, "bad_request")
		if _, message := r5ErrorCode(t, raw); message != "invalid path" {
			t.Fatalf("workspace %q message %q, want invalid path", target, message)
		}
	}
	// The no-argument call is a 400, not the home directory.
	resp, raw := site.r24Workspace("")
	r5WantError(t, resp.StatusCode, raw, http.StatusBadRequest, "bad_request")
}

// TestR24WorkspaceRouteSecurity: cookie required, no state change on GET, JSON
// 405 for other methods and no path in any refusal.
func TestR24WorkspaceRouteSecurity(t *testing.T) {
	home := r5Home(t)
	work := r5MustMkdir(t, filepath.Join(home, "work"))
	site := r5Start(t, Options{})

	// No cookie: the middleware refuses before the handler.
	resp, raw := r5DoAnonymous(t, site.base, http.MethodGet, "/api/fs/workspace?path="+pathQuery(work), nil)
	r5WantError(t, resp.StatusCode, raw, http.StatusUnauthorized, "unauthorized")
	// A foreign Origin is refused for the read too.
	req, err := http.NewRequest(http.MethodGet, site.base+"/api/fs/workspace?path="+pathQuery(work), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "http://evil.example")
	resp, err = site.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw = r24ReadAll(t, resp)
	r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
	// A wrong method is the standard JSON 405 once authenticated.
	resp, raw = site.r5Do(http.MethodPost, "/api/fs/workspace?path="+pathQuery(work), nil, true)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST workspace: %d %s", resp.StatusCode, raw)
	}
	if code, _ := r5ErrorCode(t, raw); code != "bad_request" {
		t.Fatalf("POST workspace error code %q", code)
	}

	// The read leaves the tree unchanged.
	before, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	site.r24WorkspaceOK(work)
	site.r24Workspace("/")
	after, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != len(after) {
		t.Fatalf("workspace checks changed the tree: %d -> %d", len(before), len(after))
	}
}
