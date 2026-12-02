package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// R5 route tests. They drive Server.Handler (token exchange, then cookie and
// Host/Origin middleware) with a throwaway $HOME and $KONSOLAI_CONFIG, so no
// test ever reads or writes the real configuration or home directory.

const r5Token = "r5-route-token"

// r5Site is one authenticated server plus its base URL.
type r5Site struct {
	t       *testing.T
	srv     *Server
	base    string
	browser *http.Client
}

// r5Start builds one server with the R5 routes mounted by extraRoutes and
// performs the real token exchange.
func r5Start(t *testing.T, opts Options) *r5Site {
	t.Helper()
	opts.Token = r5Token
	if opts.CWD == "" {
		opts.CWD = t.TempDir()
	}
	if opts.LogWriter == nil {
		opts.LogWriter = io.Discard
	}
	srv, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	t.Cleanup(srv.Shutdown)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := browser.Get(h.URL + "/?token=" + r5Token)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("token exchange: %d", resp.StatusCode)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("token exchange cookies %+v", cookies)
	}
	u, err := url.Parse(h.URL)
	if err != nil {
		t.Fatal(err)
	}
	jar.SetCookies(u, cookies)
	return &r5Site{t: t, srv: srv, base: h.URL, browser: browser}
}

// r5Do sends one request through the middleware. origin attaches the matching
// loopback Origin header (required for state-changing methods).
func (r *r5Site) r5Do(method, path string, body []byte, origin bool) (*http.Response, []byte) {
	r.t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, r.base+path, reader)
	if err != nil {
		r.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin {
		req.Header.Set("Origin", "http://"+strings.TrimPrefix(r.base, "http://"))
	}
	resp, err := r.browser.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		r.t.Fatal(err)
	}
	return resp, raw
}

// r5DoAnonymous sends one request with no cookie at all.
func r5DoAnonymous(t *testing.T, base, method, path string, body []byte) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, base+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return resp, raw
}

// r5Decode decodes one JSON body.
func r5Decode(t *testing.T, raw []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
}

// r5ErrorCode decodes the standard error body code and message.
func r5ErrorCode(t *testing.T, raw []byte) (string, string) {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	r5Decode(t, raw, &body)
	return body.Error.Code, body.Error.Message
}

// r5WantError asserts one error status and code.
func r5WantError(t *testing.T, status int, raw []byte, wantStatus int, wantCode string) {
	t.Helper()
	if status != wantStatus {
		t.Fatalf("status %d body %s, want %d", status, raw, wantStatus)
	}
	code, message := r5ErrorCode(t, raw)
	if code != wantCode {
		t.Fatalf("error code %q message %q, want code %q", code, message, wantCode)
	}
	if strings.ContainsAny(message, "/\n") {
		t.Fatalf("error message leaks a path: %q", message)
	}
}

// r5Home creates a throwaway HOME and points KONSOLAI_CONFIG at the (missing)
// config file inside it, so nothing outside the test is ever read.
func r5Home(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KONSOLAI_CONFIG", filepath.Join(home, ".config", "konsolai", "config.yaml"))
	return home
}

// r5MustMkdir creates a directory or fails the test.
func r5MustMkdir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// r5FSListing is one GET /api/fs/list body.
type r5FSListing struct {
	Path    string `json:"path"`
	Entries []struct {
		Name string `json:"name"`
		Path string `json:"path"`
	} `json:"entries"`
	Truncated bool `json:"truncated"`
}

// r5List performs one GET /api/fs/list with the cookie.
func (r *r5Site) r5List(query string) (*http.Response, []byte) {
	r.t.Helper()
	target := "/api/fs/list"
	if query != "" {
		target += "?" + query
	}
	return r.r5Do(http.MethodGet, target, nil, false)
}

// r5ListOK performs one listing and returns the decoded body.
func (r *r5Site) r5ListOK(query string) r5FSListing {
	r.t.Helper()
	resp, raw := r.r5List(query)
	if resp.StatusCode != http.StatusOK {
		r.t.Fatalf("GET /api/fs/list?%s: %d %s", query, resp.StatusCode, raw)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		r.t.Fatalf("content-type %q", ct)
	}
	var body r5FSListing
	r5Decode(r.t, raw, &body)
	return body
}

// r5Mkdir posts one mkdir request through the middleware.
func (r *r5Site) r5Mkdir(parent, name string, origin bool) (*http.Response, []byte) {
	r.t.Helper()
	body, err := json.Marshal(map[string]any{"path": parent, "name": name})
	if err != nil {
		r.t.Fatal(err)
	}
	return r.r5Do(http.MethodPost, "/api/fs/mkdir", body, origin)
}

func TestFSRoutesRequireCookieAndOrigin(t *testing.T) {
	home := r5Home(t)
	dir := r5MustMkdir(t, filepath.Join(home, "work"))
	site := r5Start(t, Options{})

	// Every authenticated answer carries the standard security headers.
	for _, path := range []string{"/api/fs/list", "/api/fs/workspace?path=/", "/api/workspaces"} {
		resp, _ := site.r5Do(http.MethodGet, path, nil, false)
		csp := resp.Header.Get("Content-Security-Policy")
		if !strings.Contains(csp, "default-src 'none'") || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: missing security headers (CSP %q)", path, csp)
		}
	}
	// No cookie: 401 on both routes before any handler.
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/fs/list"},
		{http.MethodGet, "/api/fs/workspace?path=/"},
		{http.MethodPost, "/api/fs/mkdir"},
	} {
		resp, raw := r5DoAnonymous(t, site.base, tc.method, tc.path, []byte(`{"path":"`+dir+`","name":"x"}`))
		r5WantError(t, resp.StatusCode, raw, http.StatusUnauthorized, "unauthorized")
	}
	// A GET with a foreign Origin is 403; the cookie is fine.
	req, err := http.NewRequest(http.MethodGet, site.base+"/api/fs/list", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "http://evil.example")
	resp, err := site.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")

	// A state-changing request needs the matching loopback Origin.
	resp, raw = site.r5Mkdir(dir, "made", false)
	r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
	req, err = http.NewRequest(http.MethodPost, site.base+"/api/fs/mkdir", strings.NewReader(`{"path":"`+dir+`","name":"made"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "http://evil.example")
	resp, err = site.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
	if _, err := os.Stat(filepath.Join(dir, "made")); !os.IsNotExist(err) {
		t.Fatalf("refused mkdir created a directory (stat err %v)", err)
	}
	if resp, raw := site.r5Mkdir(dir, "made", true); resp.StatusCode != http.StatusCreated {
		t.Fatalf("authorized mkdir: %d %s", resp.StatusCode, raw)
	}
}

func TestFSListDefaultsToHomeAndListsOnlyVisibleDirectories(t *testing.T) {
	home := r5Home(t)
	r5MustMkdir(t, filepath.Join(home, "beta"))
	r5MustMkdir(t, filepath.Join(home, "alpha"))
	r5MustMkdir(t, filepath.Join(home, ".hidden-dir"))
	r5MustMkdir(t, filepath.Join(home, ".git"))
	if err := os.WriteFile(filepath.Join(home, "note.txt"), []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	site := r5Start(t, Options{})

	body := site.r5ListOK("")
	if body.Path != home {
		t.Fatalf("default path %q, want %q", body.Path, home)
	}
	if len(body.Entries) != 2 || body.Entries[0].Name != "alpha" || body.Entries[1].Name != "beta" {
		t.Fatalf("entries %+v, want alpha and beta only (no files, no hidden)", body.Entries)
	}
	if body.Entries[0].Path != filepath.Join(home, "alpha") {
		t.Fatalf("entry path %q", body.Entries[0].Path)
	}
	if body.Truncated {
		t.Fatal("truncated set on a small directory")
	}
	// Directories only: no sizes or contents cross the API.
	raw := site.r5ListOK("hidden=1")
	if len(raw.Entries) != 4 {
		t.Fatalf("hidden entries %+v", raw.Entries)
	}
	names := []string{raw.Entries[0].Name, raw.Entries[1].Name, raw.Entries[2].Name, raw.Entries[3].Name}
	want := []string{".git", ".hidden-dir", "alpha", "beta"}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("hidden order %v, want %v", names, want)
		}
	}
}

func TestFSListBrowsesOutsideHomeAndTmp(t *testing.T) {
	home := r5Home(t)
	inside := r5MustMkdir(t, filepath.Join(home, "inside"))
	file := filepath.Join(home, "plain.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	site := r5Start(t, Options{})

	// Open browsing: any absolute, existing directory the process can read is
	// listed, no matter where it lives (the old $HOME//tmp confinement is gone).
	for _, dir := range []string{"/etc", "/usr/local", "/"} {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		body := site.r5ListOK("path=" + url.QueryEscape(dir))
		if body.Path != dir {
			t.Fatalf("%s listing path %q", dir, body.Path)
		}
		if len(body.Entries) == 0 {
			t.Fatalf("%s listing is empty", dir)
		}
	}
	for _, tc := range []struct {
		name string
		path string
	}{
		{name: "relative", path: "inside"},
		{name: "missing", path: filepath.Join(home, "absent")},
		{name: "file not dir", path: file},
	} {
		resp, raw := site.r5List("path=" + url.QueryEscape(tc.path))
		r5WantError(t, resp.StatusCode, raw, http.StatusBadRequest, "bad_request")
	}
	// A parent of HOME is a normal directory now: browsing resolves it instead
	// of refusing the escape.
	parent := filepath.Dir(home)
	if body := site.r5ListOK("path=" + url.QueryEscape(parent)); body.Path != parent {
		t.Fatalf("parent listing path %q, want %q", body.Path, parent)
	}
	// A directory inside /tmp and a directory inside HOME both list.
	if body := site.r5ListOK("path=" + url.QueryEscape(inside)); body.Path != inside {
		t.Fatalf("inside listing path %q", body.Path)
	}
	tmp := t.TempDir()
	if body := site.r5ListOK("path=" + url.QueryEscape(tmp)); body.Path != tmp {
		t.Fatalf("tmp listing path %q", body.Path)
	}
}

func TestFSListResolvesSymlinksAndRefusesSensitiveTargets(t *testing.T) {
	home := r5Home(t)
	real := r5MustMkdir(t, filepath.Join(home, "real"))
	r5MustMkdir(t, filepath.Join(real, "child"))
	sensitive := r5MustMkdir(t, filepath.Join(home, ".ssh"))
	if err := os.Symlink("/etc", filepath.Join(home, "link-etc")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/tmp", filepath.Join(home, "link-tmp")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(home, "link-real")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sensitive, filepath.Join(home, "link-sensitive")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, "plain.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(home, "link-file")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "gone"), filepath.Join(home, "link-broken")); err != nil {
		t.Fatal(err)
	}
	site := r5Start(t, Options{})

	// A symlink resolves to any readable directory it names.
	if body := site.r5ListOK("path=" + url.QueryEscape(filepath.Join(home, "link-etc"))); body.Path != "/etc" {
		t.Fatalf("link-etc resolved to %q, want /etc", body.Path)
	}
	if body := site.r5ListOK("path=" + url.QueryEscape(filepath.Join(home, "link-tmp"))); body.Path != "/tmp" {
		t.Fatalf("link-tmp resolved to %q, want /tmp", body.Path)
	}
	body := site.r5ListOK("path=" + url.QueryEscape(filepath.Join(home, "link-real")))
	if body.Path != real || len(body.Entries) != 1 || body.Entries[0].Name != "child" {
		t.Fatalf("link-real listing %+v", body)
	}
	// The refusal applies to the resolved target, so a link cannot reach a
	// sensitive tree.
	resp, raw := site.r5List("path=" + url.QueryEscape(filepath.Join(home, "link-sensitive")))
	r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
	// A listing shows directory entries only: the symlinked directories appear
	// (resolved later when entered), the file link and the broken link do not.
	homeListing := site.r5ListOK("hidden=1")
	names := make([]string, 0, len(homeListing.Entries))
	for _, entry := range homeListing.Entries {
		names = append(names, entry.Name)
	}
	for _, want := range []string{"link-real", "link-tmp", "link-etc", "link-sensitive"} {
		found := false
		for _, name := range names {
			if name == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("listing %v misses %q", names, want)
		}
	}
	for _, banned := range []string{"link-file", "link-broken", "plain.txt"} {
		for _, name := range names {
			if name == banned {
				t.Fatalf("listing %v contains non-directory %q", names, banned)
			}
		}
	}
	// A file or a broken link is not a directory.
	resp, raw = site.r5List("path=" + url.QueryEscape(filepath.Join(home, "link-file")))
	r5WantError(t, resp.StatusCode, raw, http.StatusBadRequest, "bad_request")
	resp, raw = site.r5List("path=" + url.QueryEscape(filepath.Join(home, "link-broken")))
	r5WantError(t, resp.StatusCode, raw, http.StatusBadRequest, "bad_request")
}

func TestFSListRefusesSensitiveDirectories(t *testing.T) {
	home := r5Home(t)
	sensitive := []string{
		".ssh",
		".gnupg",
		".aws",
		".azure",
		".kube",
		".docker",
		".password-store",
		filepath.Join(".local", "share", "keyrings"),
		".mozilla",
		filepath.Join(".config", "google-chrome"),
		filepath.Join(".config", "chromium"),
		filepath.Join(".config", "BraveSoftware"),
		filepath.Join(".config", "konsolai"),
	}
	for _, sub := range sensitive {
		dir := r5MustMkdir(t, filepath.Join(home, sub))
		r5MustMkdir(t, filepath.Join(dir, "child"))
	}
	site := r5Start(t, Options{})

	for _, sub := range sensitive {
		dir := filepath.Join(home, sub)
		for _, target := range []string{dir, filepath.Join(dir, "child")} {
			resp, raw := site.r5List("path=" + url.QueryEscape(target))
			r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
			resp, raw = site.r5Mkdir(dir, "new-child", true)
			r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
		}
	}
	// Listing the parent is allowed and shows only names: the page cannot read
	// the sensitive contents through it.
	site.r5ListOK("hidden=1")
}

func TestFSListRefusesSymlinksThatEscape(t *testing.T) {
	home := r5Home(t)
	real := r5MustMkdir(t, filepath.Join(home, "real"))
	r5MustMkdir(t, filepath.Join(real, "child"))
	if err := os.Symlink("/etc", filepath.Join(home, "link-etc")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/tmp", filepath.Join(home, "link-tmp")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(home, "link-real")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, "plain.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(home, "link-file")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "gone"), filepath.Join(home, "link-broken")); err != nil {
		t.Fatal(err)
	}
	site := r5Start(t, Options{})

	resp, raw := site.r5List("path=" + url.QueryEscape(filepath.Join(home, "link-etc")))
	r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
	// /tmp itself is inside the confinement.
	body := site.r5ListOK("path=" + url.QueryEscape(filepath.Join(home, "link-tmp")))
	if body.Path != "/tmp" {
		t.Fatalf("link-tmp resolved to %q, want /tmp", body.Path)
	}
	// A symlink to another directory inside HOME resolves and is allowed.
	body = site.r5ListOK("path=" + url.QueryEscape(filepath.Join(home, "link-real")))
	if body.Path != real || len(body.Entries) != 1 || body.Entries[0].Name != "child" {
		t.Fatalf("link-real listing %+v", body)
	}
	// A listing shows directory entries only: the symlinked directory appears
	// (resolved later when entered), the file link and the broken link do not.
	homeListing := site.r5ListOK("hidden=1")
	names := make([]string, 0, len(homeListing.Entries))
	for _, entry := range homeListing.Entries {
		names = append(names, entry.Name)
	}
	for _, want := range []string{"link-real", "link-tmp", "link-etc"} {
		found := false
		for _, name := range names {
			if name == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("listing %v misses %q", names, want)
		}
	}
	for _, banned := range []string{"link-file", "link-broken", "plain.txt"} {
		for _, name := range names {
			if name == banned {
				t.Fatalf("listing %v contains non-directory %q", names, banned)
			}
		}
	}
	// A file or a broken link is not a directory.
	resp, raw = site.r5List("path=" + url.QueryEscape(filepath.Join(home, "link-file")))
	r5WantError(t, resp.StatusCode, raw, http.StatusBadRequest, "bad_request")
	resp, raw = site.r5List("path=" + url.QueryEscape(filepath.Join(home, "link-broken")))
	r5WantError(t, resp.StatusCode, raw, http.StatusBadRequest, "bad_request")
}

func TestFSListCapsEntriesAndSetsTruncated(t *testing.T) {
	home := r5Home(t)
	root := r5MustMkdir(t, filepath.Join(home, "many"))
	for i := 0; i < 1001; i++ {
		dir := filepath.Join(root, fmt.Sprintf("d%04d", i))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	small := r5MustMkdir(t, filepath.Join(home, "small"))
	r5MustMkdir(t, filepath.Join(small, "one"))
	site := r5Start(t, Options{})

	body := site.r5ListOK("path=" + url.QueryEscape(root))
	if !body.Truncated || len(body.Entries) != 1000 {
		t.Fatalf("many listing: %d entries truncated=%v, want 1000/true", len(body.Entries), body.Truncated)
	}
	body = site.r5ListOK("path=" + url.QueryEscape(small))
	if body.Truncated || len(body.Entries) != 1 {
		t.Fatalf("small listing: %d entries truncated=%v", len(body.Entries), body.Truncated)
	}
}

func TestFSListHonoursExtraReadDeny(t *testing.T) {
	home := r5Home(t)
	denied := r5MustMkdir(t, filepath.Join(home, "private-zone"))
	child := r5MustMkdir(t, filepath.Join(denied, "child"))
	allowed := r5MustMkdir(t, filepath.Join(home, "public-zone"))
	cfgDir := filepath.Join(home, ".config", "konsolai")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := "defaults:\n  safety:\n    extra_read_deny:\n      - " + denied + "\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	site := r5Start(t, Options{})

	for _, target := range []string{denied, child} {
		resp, raw := site.r5List("path=" + url.QueryEscape(target))
		r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
	}
	if body := site.r5ListOK("path=" + url.QueryEscape(allowed)); body.Path != allowed {
		t.Fatalf("allowed listing path %q", body.Path)
	}
	resp, raw := site.r5Mkdir(denied, "nope", true)
	r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
}

func TestFSMkdir(t *testing.T) {
	home := r5Home(t)
	parent := r5MustMkdir(t, filepath.Join(home, "work"))
	file := filepath.Join(home, "plain.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	site := r5Start(t, Options{})

	// Happy path: a new plain directory, 201 with its path.
	resp, raw := site.r5Mkdir(parent, "new-folder", true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("mkdir: %d %s", resp.StatusCode, raw)
	}
	var made struct {
		Path string `json:"path"`
	}
	r5Decode(t, raw, &made)
	wantPath := filepath.Join(parent, "new-folder")
	if made.Path != wantPath {
		t.Fatalf("mkdir path %q, want %q", made.Path, wantPath)
	}
	if st, err := os.Stat(wantPath); err != nil || !st.IsDir() {
		t.Fatalf("mkdir did not create a directory: %v", err)
	}
	// A second mkdir of the same name is a conflict, never an overwrite.
	resp, raw = site.r5Mkdir(parent, "new-folder", true)
	r5WantError(t, resp.StatusCode, raw, http.StatusConflict, "bad_request")

	// A file with that name is also a conflict.
	resp, raw = site.r5Mkdir(home, "plain.txt", true)
	r5WantError(t, resp.StatusCode, raw, http.StatusConflict, "bad_request")

	for _, tc := range []struct {
		name   string
		body   []byte
		status int
		code   string
	}{
		{name: "missing parent", body: r5JSON(t, map[string]any{"path": filepath.Join(home, "absent"), "name": "x"}), status: http.StatusBadRequest, code: "bad_request"},
		{name: "parent is file", body: r5JSON(t, map[string]any{"path": file, "name": "x"}), status: http.StatusBadRequest, code: "bad_request"},
		{name: "relative parent", body: r5JSON(t, map[string]any{"path": "work", "name": "x"}), status: http.StatusBadRequest, code: "bad_request"},
		{name: "outside parent", body: r5JSON(t, map[string]any{"path": "/etc", "name": "x"}), status: http.StatusForbidden, code: "forbidden"},
		{name: "missing name", body: r5JSON(t, map[string]any{"path": parent}), status: http.StatusBadRequest, code: "bad_request"},
		{name: "missing path", body: r5JSON(t, map[string]any{"name": "x"}), status: http.StatusBadRequest, code: "bad_request"},
		{name: "empty name", body: r5JSON(t, map[string]any{"path": parent, "name": ""}), status: http.StatusBadRequest, code: "bad_request"},
		{name: "dot", body: r5JSON(t, map[string]any{"path": parent, "name": "."}), status: http.StatusBadRequest, code: "bad_request"},
		{name: "dotdot", body: r5JSON(t, map[string]any{"path": parent, "name": ".."}), status: http.StatusBadRequest, code: "bad_request"},
		{name: "slash", body: r5JSON(t, map[string]any{"path": parent, "name": "a/b"}), status: http.StatusBadRequest, code: "bad_request"},
		{name: "backslash", body: r5JSON(t, map[string]any{"path": parent, "name": `a\b`}), status: http.StatusBadRequest, code: "bad_request"},
		{name: "control", body: r5JSON(t, map[string]any{"path": parent, "name": "a\x01b"}), status: http.StatusBadRequest, code: "bad_request"},
		{name: "too long", body: r5JSON(t, map[string]any{"path": parent, "name": strings.Repeat("é", 65)}), status: http.StatusBadRequest, code: "bad_request"},
		{name: "spaces only", body: r5JSON(t, map[string]any{"path": parent, "name": "   "}), status: http.StatusBadRequest, code: "bad_request"},
	} {
		resp, raw := site.r5Do(http.MethodPost, "/api/fs/mkdir", tc.body, true)
		r5WantError(t, resp.StatusCode, raw, tc.status, tc.code)
	}
	// A malformed body is a 400 too.
	resp, raw = site.r5Do(http.MethodPost, "/api/fs/mkdir", []byte("{"), true)
	r5WantError(t, resp.StatusCode, raw, http.StatusBadRequest, "bad_request")

	// The 64-rune limit is inclusive.
	longName := strings.Repeat("é", 64)
	resp, raw = site.r5Mkdir(parent, longName, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("64-rune name: %d %s", resp.StatusCode, raw)
	}
	// Creating under a sensitive directory is refused, and a sensitive name is
	// refused even before it exists.
	sensitive := r5MustMkdir(t, filepath.Join(home, ".ssh"))
	resp, raw = site.r5Mkdir(sensitive, "child", true)
	r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
	os.RemoveAll(sensitive)
	resp, raw = site.r5Mkdir(home, ".ssh", true)
	r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
	if _, err := os.Stat(filepath.Join(home, ".ssh")); !os.IsNotExist(err) {
		t.Fatalf("refused mkdir created the sensitive directory (stat err %v)", err)
	}
}

// r5JSON marshals one test body.
func r5JSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestFSWrongMethodsStayJSON(t *testing.T) {
	r5Home(t)
	site := r5Start(t, Options{})
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/fs/list"},
		{http.MethodGet, "/api/fs/mkdir"},
		{http.MethodDelete, "/api/fs/list"},
	} {
		resp, raw := site.r5Do(tc.method, tc.path, nil, true)
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s: %d %s", tc.method, tc.path, resp.StatusCode, raw)
		}
		if code, _ := r5ErrorCode(t, raw); code != "bad_request" {
			t.Fatalf("%s %s error code %q", tc.method, tc.path, code)
		}
	}
}

func TestFSNoModelFacingToolAdded(t *testing.T) {
	root := t.TempDir()
	guard, err := safety.NewAt(root, root)
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry(guard, io.Discard, nil, nil, nil)
	names := make([]string, 0, 16)
	for _, spec := range reg.Specs() {
		names = append(names, spec.Function.Name)
	}
	want := map[string]bool{
		"run_shell": true, "write_file": true, "read_file": true, "list_dir": true,
		"search": true, "find_files": true, "edit_file": true, "propose_plan": true,
		"remember": true, "web_fetch": true, "recall": true, "export_doc": true,
		"outline": true, "finish": true,
	}
	if len(names) != len(want) {
		t.Fatalf("model tool count %d (%v), want %d", len(names), names, len(want))
	}
	for _, name := range names {
		if !want[name] {
			t.Fatalf("unexpected model-facing tool %q", name)
		}
	}
	banned := map[string]bool{"workspaces": true, "fs_list": true, "mkdir": true, "delete_session": true, "delete_dir": true, "rm": true}
	for _, name := range names {
		if banned[name] {
			t.Fatalf("R5 action is reachable from a model tool: %q", name)
		}
	}
}

func TestFSMkdirLogsOnlyTheOutcome(t *testing.T) {
	home := r5Home(t)
	var log bytes.Buffer
	site := r5Start(t, Options{LogWriter: &log})
	parent := r5MustMkdir(t, filepath.Join(home, "logged"))

	if resp, raw := site.r5Mkdir(parent, "made", true); resp.StatusCode != http.StatusCreated {
		t.Fatalf("mkdir: %d %s", resp.StatusCode, raw)
	}
	if resp, raw := site.r5Mkdir(parent, "made", true); resp.StatusCode != http.StatusConflict {
		t.Fatalf("existing mkdir: %d %s", resp.StatusCode, raw)
	}
	// A refused sensitive mkdir logs the outcome only, never the path.
	resp, raw := site.r5Mkdir(parent, "..", true)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid mkdir: %d %s", resp.StatusCode, raw)
	}
	sensitive := r5MustMkdir(t, filepath.Join(home, ".ssh"))
	if resp, raw := site.r5Mkdir(sensitive, "child", true); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("sensitive mkdir: %d %s", resp.StatusCode, raw)
	}
	text := log.String()
	for _, want := range []string{"fs mkdir: created", "fs mkdir: exists", "fs mkdir: invalid", "fs mkdir: refused"} {
		if !strings.Contains(text, want) {
			t.Fatalf("log %q misses %q", text, want)
		}
	}
	if strings.Contains(text, home) || strings.Contains(text, ".ssh") || strings.Contains(text, "child") {
		t.Fatalf("log leaks a path: %q", text)
	}
}

func TestWorkspacePathSeamForTurns(t *testing.T) {
	home := r5Home(t)
	work := r5MustMkdir(t, filepath.Join(home, "work"))
	inside := r5MustMkdir(t, filepath.Join(home, "work", "inside"))
	sensitive := r5MustMkdir(t, filepath.Join(home, ".ssh"))
	sensitiveChild := r5MustMkdir(t, filepath.Join(sensitive, "child"))
	if err := os.Symlink("/etc", filepath.Join(home, "link-etc")); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	site := r5Start(t, Options{})

	for _, okPath := range []string{work, inside, tmp} {
		got, pathErr := site.srv.resolveWorkspacePath(okPath)
		if pathErr != nil {
			t.Fatalf("workspace %q: %+v", okPath, pathErr)
		}
		if got != filepath.Clean(okPath) {
			t.Fatalf("workspace %q resolved to %q", okPath, got)
		}
	}
	for _, tc := range []struct {
		path   string
		status int
		code   string
	}{
		{path: filepath.Join(home, "absent"), status: http.StatusBadRequest, code: "bad_request"},
		{path: "relative", status: http.StatusBadRequest, code: "bad_request"},
		{path: "", status: http.StatusBadRequest, code: "bad_request"},
		{path: "/etc", status: http.StatusForbidden, code: "forbidden"},
		{path: sensitive, status: http.StatusForbidden, code: "forbidden"},
		{path: sensitiveChild, status: http.StatusForbidden, code: "forbidden"},
		{path: filepath.Join(home, "link-etc"), status: http.StatusForbidden, code: "forbidden"},
	} {
		resolved, pathErr := site.srv.resolveWorkspacePath(tc.path)
		if pathErr == nil {
			t.Fatalf("workspace %q accepted as %q", tc.path, resolved)
		}
		if pathErr.status != tc.status || pathErr.code != tc.code {
			t.Fatalf("workspace %q: status %d code %q, want %d/%s", tc.path, pathErr.status, pathErr.code, tc.status, tc.code)
		}
		if strings.Contains(pathErr.text, "/") || (len(tc.path) > 1 && strings.Contains(pathErr.text, tc.path)) {
			t.Fatalf("workspace error leaks a path: %q", pathErr.text)
		}
	}
}
