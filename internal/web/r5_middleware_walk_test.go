package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/session"
)

// The middleware walk is an independent adversarial review of the whole shipped
// route surface (not just the routes one feature added): every route must be
// gated by the token/cookie exchange, the loopback Host/Origin rules and the
// CSRF Origin rule for state-changing methods, and every answer must carry the
// CSP/nosniff headers. A route registered outside s.security (or a handler that
// answers before the checks) fails this test.
const mwWalkToken = "middleware-walk-token"
const mwWalkServerHost = "127.0.0.1:8080"

// mwWalkRoute is one route/method pair of the documented surface.
type mwWalkRoute struct {
	method string
	target string
	// mutation marks a state-changing request: it needs the loopback Origin.
	mutation bool
	// registered marks a route whose handler exists today, so a same-origin
	// request must not fall through to the mux's plain-text 404.
	registered bool
	// body is the invalid message used for mutations, so reaching the handler
	// never starts a turn or writes state.
	body string
}

// mwWalkRoutes is every documented route of the shipped contract (docs/web-api.md
// v0.8 sections that are merged on this tree). Routes that another track will
// add later are intentionally absent; this is the surface that exists now.
func mwWalkRoutes() []mwWalkRoute {
	invalidJSON := "{"
	return []mwWalkRoute{
		{method: http.MethodGet, target: "/", registered: true},
		{method: http.MethodGet, target: "/assets/app.js", registered: true},
		{method: http.MethodGet, target: "/assets/app.css", registered: true},
		{method: http.MethodGet, target: "/favicon.ico", registered: true},
		{method: http.MethodGet, target: "/api/bootstrap", registered: true},
		{method: http.MethodGet, target: "/api/status", registered: true},
		{method: http.MethodGet, target: "/api/commands", registered: true},
		{method: http.MethodGet, target: "/api/sessions", registered: true},
		{method: http.MethodGet, target: "/api/sessions/missing", registered: true},
		{method: http.MethodGet, target: "/api/sessions/missing/trajectory", registered: true},
		{method: http.MethodGet, target: "/api/turns/active", registered: true},
		{method: http.MethodGet, target: "/events?turn=missing", registered: true},
		{method: http.MethodGet, target: "/events?session=missing", registered: true},
		{method: http.MethodGet, target: "/api/workspaces", registered: true},
		{method: http.MethodGet, target: "/api/fs/list", registered: true},
		{method: http.MethodGet, target: "/api/sessions/clear", registered: true},
		{method: http.MethodPost, target: "/api/turns", mutation: true, registered: true, body: invalidJSON},
		{method: http.MethodPost, target: "/api/turns/abc/answer", mutation: true, registered: true, body: invalidJSON},
		{method: http.MethodPost, target: "/api/turns/abc/cancel", mutation: true, registered: true, body: ""},
		{method: http.MethodPost, target: "/api/turns/active/cancel", mutation: true, registered: true, body: ""},
		{method: http.MethodPost, target: "/api/commands/run", mutation: true, registered: true, body: invalidJSON},
		{method: http.MethodPost, target: "/api/sessions/clear", mutation: true, registered: true, body: invalidJSON},
		{method: http.MethodPatch, target: "/api/sessions/missing", mutation: true, registered: true, body: invalidJSON},
		{method: http.MethodDelete, target: "/api/sessions/missing", mutation: true, registered: true, body: ""},
		{method: http.MethodPost, target: "/api/fs/mkdir", mutation: true, registered: true, body: invalidJSON},
	}
}

// mwWalkServer is the real server plus one authenticated browser.
type mwWalkServer struct {
	t       *testing.T
	srv     *Server
	base    string
	browser *http.Client
	jar     http.CookieJar
}

// mwWalkStart builds a real server and walks its actual security chain.
func mwWalkStart(t *testing.T) *mwWalkServer {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KONSOLAI_CONFIG", home+"/config.yaml")
	srv, err := New(Options{
		Sessions: session.NewMemory(session.MemoryOptions{}), CWD: t.TempDir(), Profile: "walk", Version: "test",
		Token: mwWalkToken, History: "not-saved", Approval: "ask",
		Models: []Model{{Name: "main", Model: "test"}}, LogWriter: io.Discard,
	})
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
	resp, err := browser.Get(h.URL + "/?token=" + mwWalkToken)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("token exchange: %d", resp.StatusCode)
	}
	u, err := url.Parse(h.URL)
	if err != nil {
		t.Fatal(err)
	}
	jar.SetCookies(u, resp.Cookies())
	return &mwWalkServer{t: t, srv: srv, base: h.URL, browser: browser, jar: jar}
}

// mwWalkRequest sends one request with the explicit transport-level knobs the
// middleware reads: host, Origin, cookie value and body. It deliberately does
// not use the cookie jar, so a forged/absent cookie cannot be shadowed by the
// issued one.
func (w *mwWalkServer) mwWalkRequest(method, target, host, origin, cookie, body string) (*http.Response, []byte) {
	w.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, w.base+target, reader)
	if err != nil {
		w.t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: cookieName, Value: cookie})
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		w.t.Fatal(err)
	}
	return resp, raw
}

// mwWalkAssertHeaders checks the security headers every answer must carry.
func mwWalkAssertHeaders(t *testing.T, resp *http.Response, label string) {
	t.Helper()
	csp := resp.Header.Get("Content-Security-Policy")
	for _, part := range []string{"default-src 'none'", "script-src 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, part) {
			t.Fatalf("%s: CSP %q misses %q", label, csp, part)
		}
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("%s: X-Content-Type-Options %q", label, got)
	}
	if got := resp.Header.Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("%s: Referrer-Policy %q", label, got)
	}
}

// mwWalkErrorCode decodes the standard error body code.
func mwWalkErrorCode(t *testing.T, raw []byte) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode error body %s: %v", raw, err)
	}
	return body.Error.Code
}

// mwWalkMuxNotFound reports whether the answer is the mux's plain 404, i.e. no
// route matched: a registered route must never produce it.
func mwWalkMuxNotFound(raw []byte) bool {
	return strings.TrimSpace(string(raw)) == "404 page not found"
}

// TestMiddlewareWalkEveryRouteIsGated is the independent walk: for every
// documented route, the token exchange, the loopback Host/Origin rules, the
// cookie requirement and the CSRF Origin rule all run before the handler, and
// every answer carries the security headers. A same-origin mutation is not
// blocked by the middleware (its invalid test body proves the handler ran).
func TestMiddlewareWalkEveryRouteIsGated(t *testing.T) {
	w := mwWalkStart(t)
	allowedOrigin := "http://" + mwWalkServerHost
	foreignOrigin := "http://evil.example"

	// The exchange itself: only the real token issues a cookie.
	if resp, raw := w.mwWalkRequest(http.MethodGet, "/?token=wrong", "", "", "", ""); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong exchange token: %d %s", resp.StatusCode, raw)
	}

	for _, route := range mwWalkRoutes() {
		label := route.method + " " + route.target

		// 1. No cookie at all: 401 before the handler, with the headers.
		resp, raw := w.mwWalkRequest(route.method, route.target, "", "", "", route.body)
		mwWalkAssertHeaders(t, resp, label+" no cookie")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s without cookie: %d %s", label, resp.StatusCode, raw)
		}
		if code := mwWalkErrorCode(t, raw); code != "unauthorized" {
			t.Fatalf("%s without cookie: error code %q", label, code)
		}

		// 2. A syntactically valid but never-issued cookie is refused too.
		forged := strings.Repeat("ab", 32)
		resp, raw = w.mwWalkRequest(route.method, route.target, "", "", forged, route.body)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s forged cookie: %d %s", label, resp.StatusCode, raw)
		}

		// 3. Foreign Host: 403 before the cookie check.
		resp, raw = w.mwWalkRequest(route.method, route.target, "evil.example:8080", "", "", route.body)
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s foreign host: %d %s", label, resp.StatusCode, raw)
		}
		if code := mwWalkErrorCode(t, raw); code != "forbidden" {
			t.Fatalf("%s foreign host: error code %q", label, code)
		}

		// 4. Issued cookie + foreign Origin: 403 (CSRF backstop for GET too).
		resp, raw = w.mwWalkRequest(route.method, route.target, "", foreignOrigin, mwWalkCookieValue(t, w.jar), route.body)
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s foreign origin: %d %s", label, resp.StatusCode, raw)
		}
		if code := mwWalkErrorCode(t, raw); code != "forbidden" {
			t.Fatalf("%s foreign origin: error code %q", label, code)
		}

		if route.mutation {
			// 5. Cookie, no Origin: the CSRF rule refuses the mutation.
			resp, raw = w.mwWalkRequest(route.method, route.target, "", "", mwWalkCookieValue(t, w.jar), route.body)
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("%s without Origin: %d %s", label, resp.StatusCode, raw)
			}
			if code, _ := mwWalkErrorIs(t, raw); code != "origin header is required" {
				t.Fatalf("%s without Origin: message %q", label, code)
			}
			// 6. Cookie + matching loopback Origin: the middleware lets it
			// through; the invalid body makes the handler answer a 4xx.
			resp, raw = w.mwWalkRequest(route.method, route.target, "", allowedOrigin, mwWalkCookieValue(t, w.jar), route.body)
			mwWalkAssertHeaders(t, resp, label+" allowed mutation")
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
				t.Fatalf("%s same-origin mutation was blocked: %d %s", label, resp.StatusCode, raw)
			}
		} else {
			// 6. Cookie + matching Origin on a read: not blocked.
			resp, raw = w.mwWalkRequest(route.method, route.target, "", allowedOrigin, mwWalkCookieValue(t, w.jar), "")
			mwWalkAssertHeaders(t, resp, label+" allowed read")
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
				t.Fatalf("%s same-origin read was blocked: %d %s", label, resp.StatusCode, raw)
			}
		}
	}

	// Registered routes are really mounted (not silently falling through to the
	// mux's 404), and the init-registered R5 routes answer 200.
	for _, route := range mwWalkRoutes() {
		if !route.registered {
			continue
		}
		resp, raw := w.mwWalkRequest(route.method, route.target, "", allowedOrigin, mwWalkCookieValue(t, w.jar), route.body)
		if mwWalkMuxNotFound(raw) {
			t.Fatalf("%s %s is not registered (mux plain 404)", route.method, route.target)
		}
		_ = resp
	}
	for _, target := range []string{"/api/workspaces", "/api/fs/list"} {
		resp, raw := w.mwWalkRequest(http.MethodGet, target, "", allowedOrigin, mwWalkCookieValue(t, w.jar), "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", target, resp.StatusCode, raw)
		}
	}
}

// mwWalkCookieValue returns the issued cookie value from the jar.
func mwWalkCookieValue(t *testing.T, jar http.CookieJar) string {
	t.Helper()
	u, err := url.Parse("http://" + mwWalkServerHost)
	if err != nil {
		t.Fatal(err)
	}
	for _, cookie := range jar.Cookies(u) {
		if cookie.Name == cookieName {
			return cookie.Value
		}
	}
	t.Fatal("no issued cookie in the jar")
	return ""
}

// mwWalkErrorIs decodes the error message of a standard error body.
func mwWalkErrorIs(t *testing.T, raw []byte) (string, string) {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &body); err != nil {
		t.Fatalf("decode error body %s: %v", raw, err)
	}
	return body.Error.Message, body.Error.Code
}
