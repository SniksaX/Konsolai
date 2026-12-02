package web

// WEB-24 Track T: the middleware matrix for the routes WEB-24 adds or widens
// (sidebar project prefs, GET /api/fs/workspace, the wider GET /api/fs/list,
// POST /api/turns with a workspace, the real favicon). Every check here is
// independent of whether the owning track has merged its handler yet: the
// session-cookie, Host and CSRF-Origin rules run before the multiplexer, so a
// route added without them still fails this file. Feature-live checks (JSON
// 405s, body caps, the actual success shapes) live in the per-feature files.

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/session"
)

// r24MiddlewareSite builds the throwaway HOME and an authenticated server with
// the session service and profile the WEB-24 routes need.
func r24MiddlewareSite(t *testing.T) *r5Site {
	t.Helper()
	home := r5Home(t)
	cwd := r5MustMkdir(t, filepath.Join(home, "project"))
	return r5Start(t, Options{
		Sessions: session.NewMemory(session.MemoryOptions{}),
		CWD:      cwd, Profile: "r24-middleware",
		History: "not-saved", Approval: "ask",
		Models:    []Model{{Name: "main", Model: "test"}},
		LogWriter: io.Discard,
	})
}

// r24NewRoute is one path the WEB-24 work adds or narrows.
type r24NewRoute struct {
	method string
	target string
}

// r24NewRoutes is every route WEB-24 owns, ready for the middleware walk. The
// feature files repeat the list for their handler-specific checks.
var r24NewRoutes = []r24NewRoute{
	{http.MethodGet, "/api/project-prefs"},
	{http.MethodPut, "/api/project-prefs"},
	{http.MethodPut, "/api/project-prefs/order"},
	{http.MethodGet, "/api/fs/workspace?path=%2Ftmp"},
	{http.MethodGet, "/api/fs/list?path=%2Ftmp"},
	{http.MethodGet, "/favicon.ico"},
	{http.MethodPost, "/api/turns"},
}

// r24SecurityHeaderNames are the headers every response carries, including the
// middleware refusals.
var r24SecurityHeaderNames = []string{
	"Content-Security-Policy",
	"X-Content-Type-Options",
	"Referrer-Policy",
	"Cache-Control",
}

// TestR24NewRoutesRequireTheSessionCookie checks that every WEB-24 route is
// behind the ordinary session-cookie gate before any handler runs, and that the
// refusal is the standard JSON 401 with the security headers.
func TestR24NewRoutesRequireTheSessionCookie(t *testing.T) {
	site := r24MiddlewareSite(t)
	for _, route := range r24NewRoutes {
		t.Run(route.method+" "+route.target, func(t *testing.T) {
			resp, raw := r5DoAnonymous(t, site.base, route.method, route.target, nil)
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("anonymous %s %s: status %d body %s, want 401", route.method, route.target, resp.StatusCode, raw)
			}
			r5WantError(t, resp.StatusCode, raw, http.StatusUnauthorized, "unauthorized")
			r24RequireSecurityHeaders(t, resp)
			body := string(raw)
			if strings.Contains(body, site.srv.opts.CWD) || strings.Contains(body, os.Getenv("HOME")) {
				t.Fatalf("anonymous refusal leaks a local path: %s", raw)
			}
		})
	}
}

// TestR24NewRoutesRefuseForeignHostAndOrigin walks the Host and CSRF Origin
// rules over every WEB-24 route: a foreign Host is refused on every method, a
// foreign Origin is refused on every method, and a state-changing request
// without any Origin is refused after the cookie check. Only a loopback Origin
// reaches the route.
func TestR24NewRoutesRefuseForeignHostAndOrigin(t *testing.T) {
	site := r24MiddlewareSite(t)
	foreignOrigin := "http://evil.example"
	loopback := w22LoopbackOrigin(site)

	for _, route := range r24NewRoutes {
		t.Run(route.method+" "+route.target, func(t *testing.T) {
			// Foreign Host: refused before the cookie, Host and Origin first.
			resp, raw := w22Do(t, site, route.method, route.target, nil, "", "evil.example:1234")
			r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")
			r24RequireSecurityHeaders(t, resp)

			// Foreign Origin: refused on GET and on mutations.
			resp, raw = w22Do(t, site, route.method, route.target, nil, foreignOrigin, "")
			r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")

			if isSafeMethod(route.method) {
				return
			}
			// A mutation with the cookie but no Origin is refused with the
			// dedicated CSRF error, not a 40x from the handler.
			resp, raw = w22Do(t, site, route.method, route.target, nil, "", "")
			r5WantError(t, resp.StatusCode, raw, http.StatusForbidden, "forbidden")

			// The loopback Origin passes the middleware; whether the route
			// exists yet is the owning feature track's business.
			resp, raw = w22Do(t, site, route.method, route.target, nil, loopback, "")
			if resp.StatusCode == http.StatusForbidden {
				code, message := r5ErrorCode(t, raw)
				if code == "forbidden" && (message == "origin is not allowed" || message == "origin header is required") {
					t.Fatalf("loopback Origin %q was refused: %s", loopback, raw)
				}
			}
		})
	}
}

// TestR24GetRoutesNeverMutate checks the GET-only browsing routes leave the home
// directory tree untouched, even when they answer with the pending 404/403 of a
// not-yet-merged track.
func TestR24GetRoutesNeverMutate(t *testing.T) {
	site := r24MiddlewareSite(t)
	home := r5MustMkdir(t, os.Getenv("HOME"))
	sentinel := r5MustMkdir(t, filepath.Join(home, "sentinel"))
	if err := os.WriteFile(filepath.Join(sentinel, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := r24Tree(t, home)

	for _, target := range []string{
		"/api/project-prefs",
		"/api/fs/list?path=" + urlQuery(home),
		"/api/fs/list?path=%2Ftmp",
		"/api/fs/workspace?path=" + urlQuery(home),
		"/favicon.ico",
	} {
		resp, raw := w22Do(t, site, http.MethodGet, target, nil, "", "")
		if resp.StatusCode >= 500 {
			t.Fatalf("GET %s: status %d body %s", target, resp.StatusCode, raw)
		}
		r24RequireSecurityHeaders(t, resp)
	}

	after := r24Tree(t, home)
	if strings.Join(before, "\n") != strings.Join(after, "\n") {
		t.Fatalf("a GET browsing request changed the home tree:\nbefore %v\nafter  %v", before, after)
	}
}

// r24RequireSecurityHeaders asserts every WEB-24 response carries the ordinary
// security headers, including the middleware refusals.
func r24RequireSecurityHeaders(t *testing.T, resp *http.Response) {
	t.Helper()
	for _, name := range r24SecurityHeaderNames {
		if strings.TrimSpace(resp.Header.Get(name)) == "" {
			t.Fatalf("response %d lacks the %s header (headers %v)", resp.StatusCode, name, resp.Header)
		}
	}
}

// r24Tree lists the names under root, so a GET mutation would show up as a
// changed tree in the never-mutate checks.
func r24Tree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		if rel == "." {
			return nil
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	sort.Strings(out)
	return out
}

// urlQuery escapes one absolute path for a query string.
func urlQuery(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, "%", "%25"), "/", "%2F")
}
