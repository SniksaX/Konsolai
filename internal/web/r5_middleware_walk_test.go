package web_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// Middleware walk for the v0.8 route surface: this is an independent audit on
// top of the WEB-18 matrix. It reuses the existing securityFixture (real
// Server.Handler, real token exchange, recorder-level requests), walks every
// documented route the tree ships — including the init-registered R5 routes
// that the fixed matrix does not list yet — and proves the whole chain:
//
//	no token/cookie -> 401, never a handler answer;
//	forged cookie -> 401;
//	foreign Host -> 403 before the cookie check;
//	foreign Origin -> 403 for reads and writes;
//	state-changing method without Origin -> 403 (CSRF);
//	cookie + matching loopback Origin -> reaches the handler (no auth block);
//	CSP/nosniff/referrer headers on every answer;
//	every route is actually mounted (no plain mux 404 for a registered route).
//
// A route registered outside s.security or a handler that answers before the
// middleware fails this walk.
func TestMiddlewareWalkEveryRouteIsGated(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KONSOLAI_CONFIG", home+"/config.yaml")
	fixture := newSecurityFixture(t)
	foreignOrigin := "http://evil.example"

	// The WEB-18 matrix (existing routes) plus the init-registered R5 routes the
	// review owns. Other WEB-22 tracks append their routes here when they land.
	type extraRoute struct {
		method string
		target string
	}
	matrix := securityRoutes()
	extras := []extraRoute{
		{http.MethodGet, "/api/workspaces"},
		{http.MethodGet, "/api/fs/list"},
		{http.MethodGet, "/api/fs/workspace"},
		{http.MethodPost, "/api/fs/mkdir"},
		// v0.7.1: the folder routes behind "@" and the Open folder registration.
		{http.MethodGet, "/api/files/mentions"},
		{http.MethodGet, "/api/files/read"},
		{http.MethodPost, "/api/workspaces/open"},
	}
	for _, extra := range extras {
		matrix = append(matrix, securityRoute{method: extra.method, target: extra.target})
	}

	isMutation := func(method string) bool {
		return method != http.MethodGet && method != http.MethodHead
	}
	// A body for mutation routes: invalid JSON or empty, so a request that does
	// reach the handler never starts a turn or writes state.
	mutationBody := func(target string) io.Reader {
		switch target {
		case "/api/turns/abc/cancel", "/api/turns/active/cancel":
			return nil
		}
		return strings.NewReader("{")
	}

	for _, route := range matrix {
		label := route.method + " " + route.target
		body := func() io.Reader {
			if isMutation(route.method) {
				return mutationBody(route.target)
			}
			return nil
		}

		// 1. No credential at all: refused by the middleware with the headers.
		resp := fixture.do(route.method, route.target, body(), nil)
		assertSecurityHeaders(t, resp, label+" no cookie")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s without cookie: %d, want 401", label, resp.StatusCode)
		}
		if got := decodeSecurityError(t, resp, label+" no cookie"); got.Error.Code != "unauthorized" {
			t.Fatalf("%s without cookie: error code %q", label, got.Error.Code)
		}
		resp.Body.Close()

		// 2. A syntactically valid but never-issued cookie is refused.
		resp = fixture.do(route.method, route.target, body(), securityCookieValue(strings.Repeat("ab", 32)))
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s forged cookie: %d, want 401", label, resp.StatusCode)
		}
		resp.Body.Close()

		// 3. Foreign Host: 403 before the cookie check.
		resp = fixture.do(route.method, route.target, body(), func(req *http.Request) {
			req.Host = "evil.example:8080"
		})
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s foreign host: %d, want 403", label, resp.StatusCode)
		}
		resp.Body.Close()

		// 4. Issued cookie + foreign Origin: 403 for every method.
		resp = fixture.do(route.method, route.target, body(), func(req *http.Request) {
			fixture.withCookie(req)
			req.Header.Set("Origin", foreignOrigin)
		})
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s foreign origin: %d, want 403", label, resp.StatusCode)
		}
		resp.Body.Close()

		if isMutation(route.method) {
			// 5. Cookie, no Origin: the CSRF rule refuses the mutation.
			resp = fixture.doWithoutOrigin(route.method, route.target, body(), fixture.withCookie)
			assertSecurityHeaders(t, resp, label+" no origin")
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("%s without Origin: %d, want 403", label, resp.StatusCode)
			}
			if got := decodeSecurityError(t, resp, label+" no origin"); got.Error.Message != "origin header is required" {
				t.Fatalf("%s without Origin: message %q", label, got.Error.Message)
			}
			resp.Body.Close()

			// 6. Cookie + matching loopback Origin: not blocked by auth. The
			// invalid body makes the handler answer a 4xx (proving it ran).
			resp = fixture.do(route.method, route.target, body(), fixture.withCookie)
			assertSecurityHeaders(t, resp, label+" allowed")
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
				t.Fatalf("%s same-origin mutation was blocked: %d", label, resp.StatusCode)
			}
			if resp.StatusCode == http.StatusNotFound && isPlainMuxNotFound(resp) {
				t.Fatalf("%s same-origin mutation is not mounted (plain mux 404)", label)
			}
			resp.Body.Close()
			continue
		}

		// 6. Cookie + matching Origin on a read: not blocked, and mounted.
		resp = fixture.do(route.method, route.target, nil, fixture.withCookie)
		assertSecurityHeaders(t, resp, label+" allowed")
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			t.Fatalf("%s same-origin read was blocked: %d", label, resp.StatusCode)
		}
		if resp.StatusCode == http.StatusNotFound && isPlainMuxNotFound(resp) {
			t.Fatalf("%s same-origin read is not mounted (plain mux 404)", label)
		}
		resp.Body.Close()
	}

	// The R5 routes really answer (init registrar mounted inside the chain).
	for _, target := range []string{"/api/workspaces", "/api/fs/list"} {
		resp := fixture.do(http.MethodGet, target, nil, fixture.withCookie)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d, want 200", target, resp.StatusCode)
		}
		resp.Body.Close()
	}
	resp := fixture.do(http.MethodPost, "/api/fs/mkdir", strings.NewReader("{"), fixture.withCookie)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("/api/fs/mkdir invalid body: %d, want 400 (handler reached)", resp.StatusCode)
	}
	resp.Body.Close()
}

// isPlainMuxNotFound reports whether a response is the mux's plain 404 text,
// i.e. no registered pattern matched (as opposed to a handler's JSON 404).
func isPlainMuxNotFound(resp *http.Response) bool {
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(raw)) == "404 page not found"
}
