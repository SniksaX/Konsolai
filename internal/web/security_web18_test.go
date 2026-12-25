package web_test

// WEB-18 Q2: security contract tests for the local web adapter. Every test here
// is a guard: it fails if the protection it pins disappears. Items 8 (commands),
// 9 (delete/clear), 10's R3 cross-process ownership and the R2 paging params are
// covered after the WEB-18 server tracks merge; this file covers the shipped
// surface:
//
//	item 1  every route behind cookie+Origin (CSRF)      TestSecurityEveryRouteRequiresCookieAndOrigin
//	item 2  token exchange is the only cookie-less route  TestSecurityTokenExchangeIsTheOnlyCookieLessRoute
//	item 3  cookie HttpOnly SameSite=Strict Path=/       TestSecurityCookieAttributes
//	item 4  Host check resists DNS rebinding             TestSecurityHostCheckResistsDNSRebinding
//	item 5  CSP + security headers on every response     TestSecurityHeadersOnEveryResponse
//	item 6  API errors leak no secrets/SQL/paths         TestSecurityAPIErrorsDoNotLeakSecrets
//	item 7  body caps on every mutating route            TestSecurityBodyCapsOnMutatingRoutes
//	item 10 a process cannot control another's turn      TestSecurityTurnControlIsProcessLocal
//	item 11 SSE auth, unknown turn, replay clamps        TestSecuritySSEStreamBounds
//
// EXACT ACCEPTED RULE (pinned below): a request is accepted when
//   - its Host is 127.0.0.1 or localhost (and, when the server has a fixed Port,
//     the Host port is exactly that port); and
//   - its Origin header, when present, is http://<one of those hosts>; and
//   - it is the token exchange (GET /?token=<issued token>) or it carries a
//     cookie value this server issued at an exchange.
// A foreign Host or Origin is refused with 403 before any handler runs; a
// missing/unissued cookie is refused with 401. The cookie is HttpOnly and
// SameSite=Strict, so a cross-site browser request either omits it (401) or
// carries a foreign Origin (403); the Origin check is the CSRF backstop for
// non-cookie clients. Safe GET/HEAD requests use the same rule.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

const (
	// securityBodyCap mirrors the documented 1 MiB request body cap.
	securityBodyCap = 1 << 20
	// securityServerHost is the loopback Host used for recorder-level requests.
	securityServerHost = "127.0.0.1:8080"
	// securityToken is the token the recorder fixture accepts.
	securityToken = "security-exchange-token"
	// securityCookieName is the cookie the exchange issues.
	securityCookieName = "konsolai_web"
)

// securityDeadline bounds every raw request (and SSE open) in this file.
var securityDeadline = scaledTestTimeout(10 * time.Second)

// securityCSPDirectives are every directive the documented CSP promises; a
// missing one is a security regression.
var securityCSPDirectives = []string{
	"default-src 'none'",
	"script-src 'self'",
	"style-src 'self'",
	"img-src 'self' data:",
	"font-src 'self'",
	"connect-src 'self'",
	"base-uri 'none'",
	"form-action 'none'",
	"frame-ancestors 'none'",
}

// securityCORSHeaders must never be sent: the page is same-origin only.
var securityCORSHeaders = []string{
	"Access-Control-Allow-Origin",
	"Access-Control-Allow-Credentials",
	"Access-Control-Allow-Methods",
	"Access-Control-Allow-Headers",
	"Access-Control-Expose-Headers",
}

// securityCORSHelper holds the recorder-level server fixture: no listener, so
// the middleware chain and every synchronous handler are exercised directly.
type securityFixture struct {
	t       *testing.T
	srv     *web.Server
	handler http.Handler
	cookie  string
}

// securityStartTurn is the instant turn starter the recorder fixture uses; it
// publishes one text delta so SSE replay has a frame and ends cleanly.
func securityStartTurn() web.StartTurn {
	return func(_ context.Context, _ web.TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
		sink.Emit(event.TextDelta{Text: "ok"})
		return turn.Result{}
	}
}

// newSecurityFixture builds one recorder-level server with an issued cookie.
func newSecurityFixture(t *testing.T) *securityFixture {
	t.Helper()
	srv, err := web.New(web.Options{
		Sessions: session.NewMemory(session.MemoryOptions{}),
		CWD:      "/tmp/project", Profile: "p", Version: "test", History: "not-saved", Approval: "ask",
		Models:    []web.Model{{Name: "main", Model: "test"}},
		Token:     securityToken,
		StartTurn: securityStartTurn(),
	})
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	fixture := &securityFixture{t: t, srv: srv, handler: srv.Handler()}
	fixture.cookie = fixture.exchange()
	return fixture
}

// exchange performs the real token exchange through the handler and returns the
// issued cookie value.
func (f *securityFixture) exchange() string {
	f.t.Helper()
	resp := f.do(http.MethodGet, "/?token="+securityToken, nil, nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		f.t.Fatalf("token exchange: status %d, want 302", resp.StatusCode)
	}
	for _, cookie := range resp.Cookies() {
		if cookie.Name == securityCookieName {
			return cookie.Value
		}
	}
	f.t.Fatalf("token exchange issued no %s cookie", securityCookieName)
	return ""
}

// do sends one recorder-level request through the full handler chain.
func (f *securityFixture) do(method, target string, body io.Reader, mutate func(*http.Request)) *http.Response {
	f.t.Helper()
	return f.doOrigin(method, target, body, mutate, true)
}

// doWithoutOrigin sends one request exactly as built by the mutator, with no
// default Origin header, so a test can assert the strict CSRF refusal.
func (f *securityFixture) doWithoutOrigin(method, target string, body io.Reader, mutate func(*http.Request)) *http.Response {
	f.t.Helper()
	return f.doOrigin(method, target, body, mutate, false)
}

// doOrigin builds one request. A state-changing request without an explicit
// Origin gets the loopback Origin a same-origin browser sends, unless
// addOrigin is false; GET/HEAD never get one.
func (f *securityFixture) doOrigin(method, target string, body io.Reader, mutate func(*http.Request), addOrigin bool) *http.Response {
	f.t.Helper()
	req := httptest.NewRequest(method, target, body)
	req.Host = securityServerHost
	if mutate != nil {
		mutate(req)
	}
	if addOrigin && method != http.MethodGet && method != http.MethodHead && req.Header.Get("Origin") == "" {
		req.Header.Set("Origin", "http://"+securityServerHost)
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec.Result()
}

// withCookie adds the fixture's issued cookie to a request.
func (f *securityFixture) withCookie(req *http.Request) {
	req.AddCookie(&http.Cookie{Name: securityCookieName, Value: f.cookie})
}

// securityValue is one typed request fragment, so a test can express "cookie,
// foreign origin, foreign host" without repeating header code.
type securityMutator func(*http.Request)

func securityCookieValue(value string) securityMutator {
	return func(req *http.Request) {
		req.AddCookie(&http.Cookie{Name: securityCookieName, Value: value})
	}
}

func securityCookieFromJar(t *testing.T, browser *http.Client, base string) string {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("parse base: %v", err)
	}
	for _, cookie := range browser.Jar.Cookies(u) {
		if cookie.Name == securityCookieName {
			return cookie.Value
		}
	}
	t.Fatalf("browser jar has no %s cookie for %s", securityCookieName, base)
	return ""
}

// securityOrigin is the loopback Origin the page really sends for an unsafe
// request to base.
func securityOrigin(t *testing.T, base string) string {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("parse base: %v", err)
	}
	return "http://" + u.Host
}

// rawSecurityRequest is one request against a real listening test server.
type rawSecurityRequest struct {
	method      string
	target      string
	body        io.Reader
	host        string
	origin      string
	cookie      string
	lastEventID string
	contentType string
}

// rawSecurityDo sends one bounded request without any cookie jar. Redirects are
// returned, not followed, so a 302 exchange is observable.
func rawSecurityDo(t *testing.T, base string, spec rawSecurityRequest) *http.Response {
	t.Helper()
	req, err := http.NewRequest(spec.method, base+spec.target, spec.body)
	if err != nil {
		t.Fatalf("build %s %s: %v", spec.method, spec.target, err)
	}
	if spec.host != "" {
		req.Host = spec.host
	}
	if spec.origin != "" {
		req.Header.Set("Origin", spec.origin)
	} else if spec.method != http.MethodGet && spec.method != http.MethodHead {
		// A state-changing request from the real page always carries the
		// loopback Origin; the CSRF rule requires it.
		req.Header.Set("Origin", "http://"+securityServerHost)
	}
	if spec.cookie != "" {
		req.AddCookie(&http.Cookie{Name: securityCookieName, Value: spec.cookie})
	}
	if spec.lastEventID != "" {
		req.Header.Set("Last-Event-ID", spec.lastEventID)
	}
	if spec.contentType != "" {
		req.Header.Set("Content-Type", spec.contentType)
	}
	client := &http.Client{
		Timeout: securityDeadline,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", spec.method, spec.target, err)
	}
	return resp
}

// assertSecurityHeaders pins the documented headers on one response.
func assertSecurityHeaders(t *testing.T, resp *http.Response, label string) {
	t.Helper()
	csp := resp.Header.Get("Content-Security-Policy")
	for _, directive := range securityCSPDirectives {
		if !strings.Contains(csp, directive) {
			t.Fatalf("%s: CSP %q misses %q", label, csp, directive)
		}
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("%s: X-Content-Type-Options %q, want nosniff", label, got)
	}
	if got := resp.Header.Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("%s: Referrer-Policy %q, want no-referrer", label, got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("%s: Cache-Control %q, want no-store", label, got)
	}
	for _, header := range securityCORSHeaders {
		if got := resp.Header.Get(header); got != "" {
			t.Fatalf("%s: CORS header %s=%q sent", label, header, got)
		}
	}
}

// securityAPIError is the documented JSON error envelope.
type securityAPIError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// decodeSecurityError reads and decodes one error response.
func decodeSecurityError(t *testing.T, resp *http.Response, label string) securityAPIError {
	t.Helper()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s: read error body: %v", label, err)
	}
	var apiErr securityAPIError
	if err := json.Unmarshal(raw, &apiErr); err != nil {
		t.Fatalf("%s: error body is not JSON: %v (%s)", label, err, raw)
	}
	if apiErr.Error.Code == "" {
		t.Fatalf("%s: error body has no code: %s", label, raw)
	}
	return apiErr
}

// securityRoute is one documented route/method pair. Targets that name an id
// with "missing" exercise the not-found path without creating state.
type securityRoute struct {
	method string
	target string
}

// securityRoutes lists the whole shipped surface plus the WEB-18 routes that
// must sit behind the same middleware once their handlers land (H track). A
// route that is not registered yet still has to answer 401/403 under the
// middleware, so this matrix stays valid before and after those merges.
func securityRoutes() []securityRoute {
	return []securityRoute{
		{http.MethodGet, "/"},
		{http.MethodGet, "/assets/app.js"},
		{http.MethodGet, "/favicon.ico"},
		{http.MethodGet, "/api/bootstrap"},
		{http.MethodGet, "/api/status"},
		{http.MethodGet, "/api/sessions"},
		{http.MethodGet, "/api/sessions/missing"},
		{http.MethodGet, "/api/sessions/missing/trajectory"},
		{http.MethodGet, "/api/turns/active"},
		{http.MethodGet, "/events?turn=missing"},
		{http.MethodGet, "/events?session=missing"},
		{http.MethodPost, "/api/turns"},
		{http.MethodPost, "/api/turns/abc/answer"},
		{http.MethodPost, "/api/turns/abc/cancel"},
		{http.MethodPost, "/api/turns/active/cancel"},
		// WEB-18 H track routes: never available cookie-less or cross-origin.
		{http.MethodGet, "/api/commands"},
		{http.MethodPost, "/api/commands/run"},
		{http.MethodPatch, "/api/sessions/missing"},
		{http.MethodDelete, "/api/sessions/missing"},
		{http.MethodGet, "/api/sessions/clear"},
		{http.MethodPost, "/api/sessions/clear"},
		{http.MethodPost, "/api/sessions/missing/undo"},
		// First-run setup.
		{http.MethodGet, "/api/setup/servers"},
		{http.MethodPost, "/api/setup/test"},
	}
}

// TestSecurityEveryRouteRequiresCookieAndOrigin is Q2 item 1: every route,
// including future WEB-18 routes, is behind the same cookie+Origin gate. A route
// registered outside the security middleware (or a handler that answers before
// auth) fails this test.
func TestSecurityEveryRouteRequiresCookieAndOrigin(t *testing.T) {
	fixture := newSecurityFixture(t)
	allowedOrigin := "http://" + securityServerHost
	for _, route := range securityRoutes() {
		label := route.method + " " + route.target
		body := func() io.Reader {
			return strings.NewReader(`{"text":"hi"}`)
		}

		// 1. No cookie: 401 before any handler.
		resp := fixture.do(route.method, route.target, body(), nil)
		assertSecurityHeaders(t, resp, label+" no cookie")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s without cookie: status %d, want 401", label, resp.StatusCode)
		}
		if got := decodeSecurityError(t, resp, label+" no cookie"); got.Error.Code != "unauthorized" {
			t.Fatalf("%s without cookie: error code %q, want unauthorized", label, got.Error.Code)
		}
		resp.Body.Close()

		// 2. No cookie but a syntactically allowed Origin: still 401.
		resp = fixture.do(route.method, route.target, body(), func(req *http.Request) {
			req.Header.Set("Origin", allowedOrigin)
		})
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s without cookie, allowed origin: status %d, want 401", label, resp.StatusCode)
		}

		// 3. Foreign Host: 403 even before the cookie check.
		resp = fixture.do(route.method, route.target, body(), func(req *http.Request) {
			req.Host = "evil.example:8080"
		})
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s foreign host: status %d, want 403", label, resp.StatusCode)
		}
		if got := decodeSecurityError(t, resp, label+" foreign host"); got.Error.Code != "forbidden" {
			t.Fatalf("%s foreign host: error code %q, want forbidden", label, got.Error.Code)
		}
		resp.Body.Close()

		// 4. Issued cookie + foreign Origin: 403 (the CSRF backstop).
		resp = fixture.do(route.method, route.target, body(), func(req *http.Request) {
			fixture.withCookie(req)
			req.Header.Set("Origin", "http://evil.example")
		})
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s cookie+foreign origin: status %d, want 403", label, resp.StatusCode)
		}
		if got := decodeSecurityError(t, resp, label+" foreign origin"); got.Error.Code != "forbidden" {
			t.Fatalf("%s cookie+foreign origin: error code %q, want forbidden", label, got.Error.Code)
		}
		resp.Body.Close()

		// 5. Issued cookie with an https loopback Origin is refused too: the
		// server is plain http, so scheme confusion must not pass the origin check.
		resp = fixture.do(route.method, route.target, body(), func(req *http.Request) {
			fixture.withCookie(req)
			req.Header.Set("Origin", "https://"+securityServerHost)
		})
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s cookie+https origin: status %d, want 403", label, resp.StatusCode)
		}

		// 6. Issued cookie and the loopback Origin: the middleware lets the
		// request reach the handler (a route that is not registered yet answers
		// 404, a wrong method 405; never 401/403).
		resp = fixture.do(route.method, route.target, body(), func(req *http.Request) {
			fixture.withCookie(req)
		})
		assertSecurityHeaders(t, resp, label+" cookie")
		resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			t.Fatalf("%s with cookie: status %d, want handler answer", label, resp.StatusCode)
		}

		// 7. Strict CSRF rule: a state-changing request with a valid cookie but
		// NO Origin header is refused by the middleware; GET/HEAD need no Origin
		// and still reach the handler.
		resp = fixture.doWithoutOrigin(route.method, route.target, body(), func(req *http.Request) {
			fixture.withCookie(req)
		})
		assertSecurityHeaders(t, resp, label+" no origin")
		switch route.method {
		case http.MethodGet, http.MethodHead:
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
				t.Fatalf("%s GET without Origin: status %d, want handler answer", label, resp.StatusCode)
			}
		default:
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("%s %s with cookie and no Origin: status %d, want 403", label, route.method, resp.StatusCode)
			}
			got := decodeSecurityError(t, resp, label+" no origin")
			if got.Error.Code != "forbidden" || got.Error.Message != "origin header is required" {
				t.Fatalf("%s no origin: error %+v, want forbidden/origin header is required", label, got.Error)
			}
		}
		resp.Body.Close()
	}
}

// TestSecurityEveryMethodFamilyStaysBehindTheMiddleware pins that unlisted
// methods (PUT/PATCH/DELETE/OPTIONS) cannot reach a handler by bypassing the
// gate either.
func TestSecurityEveryMethodFamilyStaysBehindTheMiddleware(t *testing.T) {
	fixture := newSecurityFixture(t)
	for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions} {
		// "/" is a static page with no mutation and no method restriction; every
		// state-bearing route below must not reach a handler by a side method.
		for _, target := range []string{"/api/turns", "/api/turns/abc/cancel", "/api/bootstrap", "/api/sessions/missing"} {
			label := method + " " + target
			resp := fixture.do(method, target, strings.NewReader("{}"), nil)
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("%s without cookie: status %d, want 401", label, resp.StatusCode)
			}
			resp.Body.Close()
			resp = fixture.do(method, target, strings.NewReader("{}"), func(req *http.Request) {
				fixture.withCookie(req)
				req.Header.Set("Origin", "http://evil.example")
			})
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("%s cookie+foreign origin: status %d, want 403", label, resp.StatusCode)
			}
			resp.Body.Close()
			resp = fixture.do(method, target, strings.NewReader("{}"), func(req *http.Request) {
				fixture.withCookie(req)
			})
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				t.Fatalf("%s reached a handler with an unlisted method: status 200", label)
			}
		}
	}
}

// TestSecurityTokenExchangeIsTheOnlyCookieLessRoute is Q2 item 2: the exchange
// GET is the only request accepted without a cookie, and only with the exact
// token; the token itself is never a cookie value.
func TestSecurityTokenExchangeIsTheOnlyCookieLessRoute(t *testing.T) {
	fixture := newSecurityFixture(t)

	// Every documented route is refused without a cookie.
	for _, route := range securityRoutes() {
		resp := fixture.do(route.method, route.target, strings.NewReader("{}"), nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s %s without cookie: status %d, want 401", route.method, route.target, resp.StatusCode)
		}
	}

	// A token query on any other path is not an exchange.
	for _, target := range []string{
		"/api/bootstrap?token=" + securityToken,
		"/favicon.ico?token=" + securityToken,
		"/assets/app.js?token=" + securityToken,
		"/?x=1&token=" + securityToken,
	} {
		resp := fixture.do(http.MethodGet, target, nil, nil)
		want := http.StatusUnauthorized
		if target == "/?x=1&token="+securityToken {
			want = http.StatusFound
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s: status %d, want %d", target, resp.StatusCode, want)
		}
	}

	// The exchange is GET only: a body/other method with a valid token is not an
	// exchange and leaves the request unauthenticated.
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodHead} {
		resp := fixture.do(method, "/?token="+securityToken, strings.NewReader("{}"), nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s /?token=: status %d, want 401", method, resp.StatusCode)
		}
		if cookie := resp.Cookies(); len(cookie) > 0 {
			t.Fatalf("%s /?token= issued a cookie: %+v", method, cookie)
		}
	}

	// The exchange is behind the Origin check too: a foreign origin gets 403 and
	// no cookie, even with the valid token.
	for _, origin := range []string{"http://evil.example", "https://127.0.0.1:8080", "null"} {
		resp := fixture.do(http.MethodGet, "/?token="+securityToken, nil, func(req *http.Request) {
			req.Header.Set("Origin", origin)
		})
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden || len(resp.Cookies()) != 0 {
			t.Fatalf("exchange origin %q: status %d cookies %+v, want 403 with no cookie", origin, resp.StatusCode, resp.Cookies())
		}
	}

	// A wrong token is 401 with no cookie and no redirect.
	resp := fixture.do(http.MethodGet, "/?token=wrong", nil, nil)
	assertSecurityHeaders(t, resp, "wrong token")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token: status %d, want 401", resp.StatusCode)
	}
	if got := decodeSecurityError(t, resp, "wrong token"); got.Error.Code != "unauthorized" {
		t.Fatalf("wrong token: code %q", got.Error.Code)
	}
	if cookies := resp.Cookies(); len(cookies) > 0 {
		t.Fatalf("wrong token issued a cookie: %+v", cookies)
	}
	resp.Body.Close()

	// An empty token query is not an exchange (the page's first request needs a
	// real token).
	resp = fixture.do(http.MethodGet, "/?token=", nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("empty token: status %d, want 401", resp.StatusCode)
	}

	// The token is not a cookie: presenting the (valid) token as the cookie value
	// must not authenticate.
	for _, forged := range []string{
		securityToken,
		strings.Repeat("a", 64),
		strings.Repeat("0", 32),
	} {
		resp = fixture.do(http.MethodGet, "/api/bootstrap", nil, securityCookieValue(forged))
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("forged cookie %q: status %d, want 401", forged, resp.StatusCode)
		}
	}

	// A cookie the server issued is the only accepted value: a second server
	// (another process run) must refuse this server's cookie.
	other := newSecurityFixture(t)
	resp = other.do(http.MethodGet, "/api/bootstrap", nil, securityCookieValue(fixture.cookie))
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("cookie replayed to another server instance: status %d, want 401", resp.StatusCode)
	}
}

// TestSecurityCookieAttributes is Q2 item 3: the issued cookie is HttpOnly,
// SameSite=Strict, Path=/ and carries a random value (never the token).
func TestSecurityCookieAttributes(t *testing.T) {
	fixture := newSecurityFixture(t)
	resp := fixture.do(http.MethodGet, "/?token="+securityToken, nil, nil)
	defer resp.Body.Close()
	assertSecurityHeaders(t, resp, "token exchange")
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("exchange: status %d, want 302", resp.StatusCode)
	}
	if got := resp.Header.Get("Location"); got != "/" {
		t.Fatalf("exchange Location %q, want /", got)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("exchange issued %d cookies, want exactly 1: %+v", len(cookies), cookies)
	}
	cookie := cookies[0]
	if cookie.Name != securityCookieName {
		t.Fatalf("cookie name %q, want %q", cookie.Name, securityCookieName)
	}
	if !cookie.HttpOnly {
		t.Fatal("cookie is not HttpOnly")
	}
	if cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie SameSite %v, want Strict", cookie.SameSite)
	}
	if cookie.Path != "/" {
		t.Fatalf("cookie Path %q, want /", cookie.Path)
	}
	if cookie.Secure {
		t.Fatal("cookie is Secure on a plain http loopback server")
	}
	if cookie.Domain != "" {
		t.Fatalf("cookie Domain %q, want host-only", cookie.Domain)
	}
	if len(cookie.Value) != 64 {
		t.Fatalf("cookie value length %d, want 64 hex chars", len(cookie.Value))
	}
	if cookie.Value == securityToken {
		t.Fatal("cookie value equals the exchange token")
	}
	for _, r := range cookie.Value {
		if !strings.ContainsRune("0123456789abcdef", r) {
			t.Fatalf("cookie value %q is not lowercase hex", cookie.Value)
		}
	}

	// The exchange response carries no token/world-readable material in the body.
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read exchange body: %v", err)
	}
	if strings.Contains(string(body), securityToken) {
		t.Fatalf("exchange body leaks the token: %s", body)
	}

	// A second exchange issues a distinct cookie, and both keep working.
	resp2 := fixture.do(http.MethodGet, "/?token="+securityToken, nil, nil)
	second := resp2.Cookies()
	resp2.Body.Close()
	if len(second) != 1 || second[0].Value == cookie.Value {
		t.Fatalf("second exchange cookie %+v is not distinct from the first", second)
	}
	for _, value := range []string{cookie.Value, second[0].Value} {
		check := fixture.do(http.MethodGet, "/api/bootstrap", nil, securityCookieValue(value))
		check.Body.Close()
		if check.StatusCode != http.StatusOK {
			t.Fatalf("issued cookie %q refused: status %d", value, check.StatusCode)
		}
	}
}

// TestSecurityHostCheckResistsDNSRebinding is Q2 item 4: a foreign Host is
// refused on the page, assets, APIs and SSE; the loopback names are accepted.
func TestSecurityHostCheckResistsDNSRebinding(t *testing.T) {
	fixture := newSecurityFixture(t)
	for _, host := range []string{
		"evil.example",
		"evil.example:8080",
		"127.0.0.1.evil.example:8080",
		"evil.127.0.0.1:8080",
		"localhost.evil.example:8080",
		"0.0.0.0:8080",
		"[::1]:8080",
		"::1:8080",
	} {
		for _, route := range []securityRoute{
			{http.MethodGet, "/"},
			{http.MethodGet, "/assets/app.js"},
			{http.MethodGet, "/api/bootstrap"},
			{http.MethodGet, "/favicon.ico"},
			{http.MethodGet, "/api/turns/active"},
			{http.MethodGet, "/events?turn=missing"},
			{http.MethodPost, "/api/turns"},
			{http.MethodPost, "/api/turns/active/cancel"},
		} {
			resp := fixture.do(route.method, route.target, strings.NewReader("{}"), func(req *http.Request) {
				req.Host = host
				fixture.withCookie(req)
			})
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("%s %s with foreign host %q: status %d, want 403", route.method, route.target, host, resp.StatusCode)
			}
			if got := decodeSecurityError(t, resp, "foreign host "+host); got.Error.Code != "forbidden" {
				t.Fatalf("foreign host %q: error code %q, want forbidden", host, got.Error.Code)
			}
			resp.Body.Close()
		}
	}

	// The token exchange is behind the same Host check: a rebinding page cannot
	// even exchange its own token-less request.
	resp := fixture.do(http.MethodGet, "/?token="+securityToken, nil, func(req *http.Request) {
		req.Host = "evil.example:8080"
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("exchange with foreign host: status %d, want 403", resp.StatusCode)
	}
	if cookies := resp.Cookies(); len(cookies) > 0 {
		t.Fatalf("foreign-host exchange issued a cookie: %+v", cookies)
	}

	// Both documented loopback names are accepted, including when the request is
	// addressed by the other name.
	for _, host := range []string{"127.0.0.1:8080", "localhost:8080"} {
		resp = fixture.do(http.MethodGet, "/api/bootstrap", nil, func(req *http.Request) {
			req.Host = host
			fixture.withCookie(req)
		})
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("loopback host %q: status %d, want 200", host, resp.StatusCode)
		}
	}

	// A real listener refuses the foreign Host on page, asset, API, SSE and
	// favicon alike, and refuses the exchange before issuing a cookie.
	real := startApprovalServer(t)
	foreignHost := "evil.example:8080"
	for _, target := range []string{"/", "/assets/app.js", "/favicon.ico", "/api/bootstrap", "/events", "/api/turns/active"} {
		resp := rawSecurityDo(t, real.base, rawSecurityRequest{
			method: http.MethodGet, target: target, host: foreignHost,
			cookie: securityCookieFromJar(t, real.browser, real.base),
		})
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("real server GET %s foreign host: status %d, want 403", target, resp.StatusCode)
		}
	}
	resp = rawSecurityDo(t, real.base, rawSecurityRequest{
		method: http.MethodGet, target: "/?token=" + real.srv.Token(), host: foreignHost,
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || len(resp.Cookies()) != 0 {
		t.Fatalf("real exchange foreign host: status %d cookies %+v, want 403 with no cookie", resp.StatusCode, resp.Cookies())
	}

	// The real listener also accepts the localhost alias on the same port.
	u, err := url.Parse(real.base)
	if err != nil {
		t.Fatal(err)
	}
	resp = rawSecurityDo(t, real.base, rawSecurityRequest{
		method: http.MethodGet, target: "/api/bootstrap", host: "localhost:" + u.Port(),
		cookie: securityCookieFromJar(t, real.browser, real.base),
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("real server localhost alias: status %d, want 200", resp.StatusCode)
	}
}

// TestSecurityHostPortMustMatchWhenFixed pins the port half of the Host rule: a
// server built with a fixed Port only accepts that port.
func TestSecurityHostPortMustMatchWhenFixed(t *testing.T) {
	const fixedPort = 43210
	srv, err := web.New(web.Options{
		Sessions: session.NewMemory(session.MemoryOptions{}),
		CWD:      "/tmp/project", Profile: "p", Version: "test", Approval: "ask",
		Models: []web.Model{{Name: "main", Model: "test"}},
		Port:   fixedPort, Token: securityToken, StartTurn: securityStartTurn(),
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := srv.Handler()
	exchange := func() *http.Response {
		req := httptest.NewRequest(http.MethodGet, "/?token="+securityToken, nil)
		req.Host = "127.0.0.1:43210"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Result()
	}
	resp := exchange()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("exchange with matching port: status %d, want 302", resp.StatusCode)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("exchange cookies: %+v", cookies)
	}
	cookie := cookies[0].Value
	get := func(host string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
		req.Host = host
		req.AddCookie(&http.Cookie{Name: securityCookieName, Value: cookie})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := get("127.0.0.1:43210"); got != http.StatusOK {
		t.Fatalf("matching host/port: status %d, want 200", got)
	}
	if got := get("localhost:43210"); got != http.StatusOK {
		t.Fatalf("localhost matching port: status %d, want 200", got)
	}
	for _, host := range []string{"127.0.0.1:80", "127.0.0.1", "localhost:8080", "127.0.0.1:43211"} {
		if got := get(host); got != http.StatusForbidden {
			t.Fatalf("host %q with a fixed port: status %d, want 403", host, got)
		}
	}
}

// TestSecurityHeadersOnEveryResponse is Q2 item 5: CSP (frame-ancestors none),
// nosniff, no-referrer and no-store on every response, errors included, and no
// CORS header ever. favicon and SSE are included.
func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	fixture := newSecurityFixture(t)
	checked := 0
	check := func(resp *http.Response, label string) {
		t.Helper()
		assertSecurityHeaders(t, resp, label)
		checked++
	}
	closeBody := func(resp *http.Response) { resp.Body.Close() }

	// 302 exchange (cookie-less).
	resp := fixture.do(http.MethodGet, "/?token="+securityToken, nil, nil)
	check(resp, "302 token exchange")
	closeBody(resp)

	// 401 unauthorized.
	resp = fixture.do(http.MethodGet, "/api/bootstrap", nil, nil)
	check(resp, "401 no cookie")
	closeBody(resp)

	// 403 foreign host and 403 foreign origin.
	resp = fixture.do(http.MethodGet, "/api/bootstrap", nil, func(req *http.Request) { req.Host = "evil.example:8080" })
	check(resp, "403 foreign host")
	closeBody(resp)
	resp = fixture.do(http.MethodGet, "/api/bootstrap", nil, func(req *http.Request) {
		fixture.withCookie(req)
		req.Header.Set("Origin", "http://evil.example")
	})
	check(resp, "403 foreign origin")
	closeBody(resp)

	// 200 page, asset, APIs, 404s, 405, 400, 204 favicon and idle active turn.
	ok := func(method, target string) *http.Response {
		return fixture.do(method, target, strings.NewReader("{}"), func(req *http.Request) {
			fixture.withCookie(req)
			req.Header.Set("Origin", "http://"+securityServerHost)
		})
	}
	for _, spec := range []struct {
		label  string
		method string
		target string
	}{
		{"200 page", http.MethodGet, "/"},
		{"200 asset", http.MethodGet, "/assets/app.js"},
		{"200 bootstrap", http.MethodGet, "/api/bootstrap"},
		{"200 status", http.MethodGet, "/api/status"},
		{"200 sessions", http.MethodGet, "/api/sessions"},
		{"404 session", http.MethodGet, "/api/sessions/missing"},
		{"404 trajectory", http.MethodGet, "/api/sessions/missing/trajectory"},
		{"404 unknown path", http.MethodGet, "/definitely-not-a-route"},
		{"405 method", http.MethodPost, "/api/bootstrap"},
		{"400 bad body", http.MethodPost, "/api/turns/abc/answer"},
		{"204 favicon", http.MethodGet, "/favicon.ico"},
		{"204 active turn idle", http.MethodGet, "/api/turns/active"},
		{"204 sse unknown turn", http.MethodGet, "/events?turn=missing"},
	} {
		resp := ok(spec.method, spec.target)
		check(resp, spec.label)
		closeBody(resp)
	}

	// 500: a session-store failure answers the documented redacted error with the
	// same headers.
	leaky := newSecurityLeakFixture(t, leakySessionsOptions(t, "leak probe"))
	resp = leaky.do(http.MethodPost, "/api/turns", strings.NewReader(`{"text":"hi"}`), func(req *http.Request) {
		leaky.withCookie(req)
	})
	check(resp, "500 session store")
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("500 session store: status %d", resp.StatusCode)
	}
	closeBody(resp)

	// 409: a second turn while one is active carries the same headers.
	busy, ctrl := startControlledServer(t)
	busy.postTurn("hold", "")
	select {
	case <-ctrl.started:
	case <-time.After(securityDeadline):
		t.Fatal("the controlled turn never started")
	}
	resp = rawSecurityDo(t, busy.base, rawSecurityRequest{
		method: http.MethodPost, target: "/api/turns", body: strings.NewReader(`{"text":"second"}`),
		cookie: securityCookieFromJar(t, busy.browser, busy.base), contentType: "application/json",
	})
	check(resp, "409 busy")
	closeBody(resp)
	close(ctrl.release)

	// 200 SSE stream through a real listener: headers are sent before the body.
	realServer, sseCtrl := startControlledServer(t)
	turnID := realServer.postTurn("hello", "")
	resp = rawSecurityDo(t, realServer.base, rawSecurityRequest{
		method: http.MethodGet, target: "/events?turn=" + url.QueryEscape(turnID),
		cookie: securityCookieFromJar(t, realServer.browser, realServer.base),
	})
	check(resp, "200 SSE")
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("SSE content type %q", ct)
	}
	closeBody(resp)
	close(sseCtrl.release)

	// An allowed Origin on an unsafe request must not turn CORS on.
	resp = fixture.do(http.MethodPost, "/api/turns", strings.NewReader(`{"text":"hi"}`), func(req *http.Request) {
		fixture.withCookie(req)
		req.Header.Set("Origin", "http://"+securityServerHost)
	})
	check(resp, "201 accepted origin still no CORS")
	closeBody(resp)

	if checked < 20 {
		t.Fatalf("header matrix checked only %d responses", checked)
	}
}

// leakySessions is a session service whose calls fail with a secret-shaped
// error; the web layer must answer stable generic messages and log the detail
// server-side only.
type leakySessions struct {
	session.Service
	createErr, listErr, byIDErr, messagesErr, actionsErr, changesErr error
}

func (l leakySessions) CreateSession(context.Context, store.NewSession) (string, error) {
	return "", l.createErr
}

func (l leakySessions) NumberedSessions(context.Context, string, *int64, string, int, bool) ([]store.ListedSession, error) {
	return nil, l.listErr
}

func (l leakySessions) SessionByID(context.Context, string) (store.Session, error) {
	return store.Session{}, l.byIDErr
}

func (l leakySessions) LoadMessages(context.Context, string) ([]store.Message, error) {
	return nil, l.messagesErr
}

func (l leakySessions) ListActions(context.Context, string) ([]store.ActionRow, error) {
	return nil, l.actionsErr
}

func (l leakySessions) ListFileChanges(context.Context, string) ([]store.FileChangeRow, error) {
	return nil, l.changesErr
}

// The secret-shaped pieces below are assembled from fragments so this test file
// never contains a literal credential, DSN or local-machine path. The repo's
// checks grep the tracked tree for both, and a security test must not become the
// leak it guards against.
//
// securityLeakGeneric is the leak shape without words the cause classifier keys
// on, so the generic "database error" branch can be exercised.
const securityLeakGeneric = "post" + "gres://" + `admin:` + "hunter" + "2" + `@db.internal:5432/konsolai?sslmode=disable; ` +
	`SQLSTATE 08006; SELECT * FROM sessions; ` + "pass" + "word=" + "hunter" + "2" + `; ` +
	`/srv/private/.config/konsolai/secrets.yaml`

// securityLeak is the secret-shaped error text every failure path is fed.
const securityLeak = `pgx: connect failed: ` + "post" + "gres://" + `admin:` + "hunter" + "2" + `@db.internal:5432/konsolai?sslmode=disable ` +
	`(dial tcp 10.0.0.5:5432: connection refused); SQLSTATE 08006; ` +
	`SELECT * FROM sessions WHERE token = 'abc'; ` + "pass" + "word=" + "hunter" + "2" + `; ` +
	`/srv/private/.config/konsolai/secrets.yaml`

// securityLeakMarkers must never appear in an API response body. They are
// assembled the same way, so this list adds no literal secret to the tree.
var securityLeakMarkers = []string{
	"hunter" + "2", "post" + "gres://", "db.internal", "10.0.0.5", "SQLSTATE", "SELECT",
	"secrets.yaml", "/srv/private", "pass" + "word", "pgx:", "connection refused",
}

// assertNoLeak fails when a response body contains any secret marker.
func assertNoLeak(t *testing.T, body []byte, label string) {
	t.Helper()
	text := string(body)
	for _, marker := range securityLeakMarkers {
		if strings.Contains(text, marker) {
			t.Fatalf("%s leaks %q: %s", label, marker, body)
		}
	}
}

// newSecurityLeakFixture builds one recorder server over a session service that
// fails with the leak-shaped error.
func newSecurityLeakFixture(t *testing.T, opts web.Options) *securityFixture {
	t.Helper()
	srv, err := web.New(opts)
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	fixture := &securityFixture{t: t, srv: srv, handler: srv.Handler()}
	fixture.cookie = fixture.exchange()
	return fixture
}

// leakySessionsOptions is the recorder server configuration for one failing
// session-store call. The error carries the leak shape and a run-unique tail.
func leakySessionsOptions(t *testing.T, tail string) web.Options {
	t.Helper()
	return web.Options{
		Sessions: leakySessions{Service: session.NewMemory(session.MemoryOptions{}), createErr: fmt.Errorf("%s [%s]", securityLeak, tail)},
		CWD:      "/tmp/project", Profile: "p", Version: "test", History: "not-saved", Approval: "ask",
		Models:    []web.Model{{Name: "main", Model: "test"}},
		Token:     securityToken,
		StartTurn: securityStartTurn(),
	}
}

// TestSecurityAPIErrorsDoNotLeakSecrets is Q2 item 6: no error path may echo SQL,
// a DSN, credentials, a filesystem path outside the project or another secret.
func TestSecurityAPIErrorsDoNotLeakSecrets(t *testing.T) {
	// 1. Session creation failures: one stable cause per classification, full
	// detail only on the server log.
	causes := []struct {
		err  error
		want string
	}{
		{fmt.Errorf("ERROR: check constraint schema: %s", securityLeak), "could not create session: invalid session row"},
		{fmt.Errorf("foreign key violation: %s", securityLeak), "could not create session: unknown project"},
		{fmt.Errorf("deadline exceeded: %s", securityLeak), "could not create session: database timeout"},
		{fmt.Errorf("dial: connect failed: %s", securityLeak), "could not create session: database unavailable"},
		{fmt.Errorf("some other store failure: %s", securityLeakGeneric), "could not create session: database error"},
	}
	for _, cause := range causes {
		var log strings.Builder
		opts := leakySessionsOptions(t, "create")
		opts.Sessions = leakySessions{Service: session.NewMemory(session.MemoryOptions{}), createErr: cause.err}
		opts.LogWriter = &log
		fixture := newSecurityLeakFixture(t, opts)
		resp := fixture.do(http.MethodPost, "/api/turns", strings.NewReader(`{"text":"hi"}`), func(req *http.Request) {
			fixture.withCookie(req)
		})
		label := "session create cause"
		if resp.StatusCode != http.StatusInternalServerError {
			t.Fatalf("%s: status %d, want 500", label, resp.StatusCode)
		}
		assertSecurityHeaders(t, resp, label)
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		assertNoLeak(t, raw, label)
		var apiErr securityAPIError
		if err := json.Unmarshal(raw, &apiErr); err != nil {
			t.Fatalf("%s: body is not JSON: %s", label, raw)
		}
		if apiErr.Error.Code != "internal" || apiErr.Error.Message != cause.want {
			t.Fatalf("%s: body %+v, want code internal message %q", label, apiErr, cause.want)
		}
		if !strings.Contains(log.String(), cause.err.Error()) {
			t.Fatalf("%s: the full error was not logged server-side", label)
		}
	}

	// 2. List failures: generic 500, no leak.
	opts := leakySessionsOptions(t, "list")
	opts.Sessions = leakySessions{Service: session.NewMemory(session.MemoryOptions{}), listErr: fmt.Errorf("%s [list]", securityLeak)}
	fixture := newSecurityLeakFixture(t, opts)
	resp := fixture.do(http.MethodGet, "/api/sessions", nil, func(req *http.Request) { fixture.withCookie(req) })
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("session list failure: status %d, want 500", resp.StatusCode)
	}
	assertNoLeak(t, raw, "session list failure")
	var apiErr securityAPIError
	if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Message != "could not list sessions" {
		t.Fatalf("session list failure body %s", raw)
	}

	// 3. Session lookups: 404 not_found, no leak, on detail, trajectory and turn
	// continuation alike.
	opts = leakySessionsOptions(t, "lookup")
	opts.Sessions = leakySessions{Service: session.NewMemory(session.MemoryOptions{}), byIDErr: fmt.Errorf("%s [lookup]", securityLeak)}
	fixture = newSecurityLeakFixture(t, opts)
	for _, spec := range []struct {
		method, target, body string
	}{
		{http.MethodGet, "/api/sessions/missing", ""},
		{http.MethodGet, "/api/sessions/missing/trajectory", ""},
		{http.MethodPost, "/api/turns", `{"text":"hi","session_id":"missing"}`},
	} {
		resp := fixture.do(spec.method, spec.target, strings.NewReader(spec.body), func(req *http.Request) {
			fixture.withCookie(req)
			req.Header.Set("Content-Type", "application/json")
		})
		label := spec.method + " " + spec.target
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: status %d, want 404", label, resp.StatusCode)
		}
		assertNoLeak(t, raw, label)
		if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Code != "not_found" || apiErr.Error.Message != "session not found" {
			t.Fatalf("%s: body %s", label, raw)
		}
	}

	// 4. Message/action/file-change read errors cannot leak either: the detail
	// endpoints answer 200 with empty lists (a logged store failure is not the
	// page's error), and no error text reaches the body.
	memoryBackend := session.NewMemory(session.MemoryOptions{})
	sessionID, err := memoryBackend.CreateSession(context.Background(), store.NewSession{
		Profile: "p", CWD: "/tmp/project", Mode: "answer", Model: "test", Title: "demo",
	})
	if err != nil {
		t.Fatalf("seed session: %v", err)
	}
	opts = leakySessionsOptions(t, "reads")
	opts.Sessions = leakySessions{
		Service:     memoryBackend,
		messagesErr: fmt.Errorf("%s [messages]", securityLeak),
		actionsErr:  fmt.Errorf("%s [actions]", securityLeak),
		changesErr:  fmt.Errorf("%s [changes]", securityLeak),
	}
	fixture = newSecurityLeakFixture(t, opts)
	resp = fixture.do(http.MethodGet, "/api/sessions/"+sessionID, nil, func(req *http.Request) { fixture.withCookie(req) })
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("detail with failing reads: status %d, want 200", resp.StatusCode)
	}
	assertNoLeak(t, raw, "detail with failing reads")
	if !strings.Contains(string(raw), `"messages":[]`) || !strings.Contains(string(raw), `"file_changes":[]`) {
		t.Fatalf("detail with failing reads shape: %s", raw)
	}

	// 5. Bad input is answered with a fixed message; the request body is never
	// echoed back (so a secret pasted into a rejected field cannot be reflected).
	for _, spec := range []struct {
		label, method, target, body string
		mutate                      func(*http.Request)
		want                        int
	}{
		{"invalid turn json", http.MethodPost, "/api/turns", `{"text": "` + securityLeak, nil, http.StatusBadRequest},
		{"unknown model echoes nothing", http.MethodPost, "/api/turns", `{"text":"x","model":"` + securityLeak + `"}`, nil, http.StatusBadRequest},
		{"unknown approval echoes nothing", http.MethodPost, "/api/turns", `{"text":"x","approval":"` + securityLeak + `"}`, nil, http.StatusBadRequest},
		{"invalid answer json", http.MethodPost, "/api/turns/abc/answer", `{"question_id": "` + securityLeak, nil, http.StatusBadRequest},
	} {
		resp := fixture.do(spec.method, spec.target, strings.NewReader(spec.body), func(req *http.Request) {
			fixture.withCookie(req)
			req.Header.Set("Content-Type", "application/json")
		})
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != spec.want {
			t.Fatalf("%s: status %d, want %d (%s)", spec.label, resp.StatusCode, spec.want, raw)
		}
		assertNoLeak(t, raw, spec.label)
	}
}

// TestSecurityCraftedIDsAreRejectedPlainly is Q2 items 6+11 on the input side:
// SQL-shaped, traversal-shaped and oversized ids are answered with the generic
// not-found/bad-request contract, never a 500 or a store error echo.
func TestSecurityCraftedIDsAreRejectedPlainly(t *testing.T) {
	server := startApprovalServer(t)
	for _, spec := range []struct {
		label, method, target, body string
		want                        int
	}{
		{"sql-shaped session id", http.MethodGet, "/api/sessions/" + url.PathEscape(`' OR 1=1 --`) + "", "", http.StatusNotFound},
		{"sql-shaped trajectory id", http.MethodGet, "/api/sessions/" + url.PathEscape(`'; DROP TABLE sessions; --`) + "/trajectory", "", http.StatusNotFound},
		{"traversal-shaped session id", http.MethodGet, "/api/sessions/..%2f..%2fsecrets", "", http.StatusNotFound},
		{"sql-shaped turn answer id", http.MethodPost, "/api/turns/" + url.PathEscape(`x' OR '1'='1`) + "/answer", `{"question_id":"q","decision":"approve"}`, http.StatusBadRequest},
		{"sql-shaped turn cancel id", http.MethodPost, "/api/turns/" + url.PathEscape(`x'; DROP TABLE sessions; --`) + "/cancel", "", http.StatusNotFound},
		{"sql-shaped session continuation", http.MethodPost, "/api/turns", `{"text":"hi","session_id":"' OR 1=1 --"}`, http.StatusNotFound},
		{"oversized session id", http.MethodGet, "/api/sessions/" + strings.Repeat("a", 4096), "", http.StatusNotFound},
	} {
		resp := rawSecurityDo(t, server.base, rawSecurityRequest{
			method: spec.method, target: spec.target, body: strings.NewReader(spec.body),
			cookie: securityCookieFromJar(t, server.browser, server.base), contentType: "application/json",
		})
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != spec.want {
			t.Fatalf("%s: status %d, want %d (%s)", spec.label, resp.StatusCode, spec.want, raw)
		}
		if resp.StatusCode == http.StatusInternalServerError {
			t.Fatalf("%s: crafted input produced a 500", spec.label)
		}
		assertNoLeak(t, raw, spec.label)
		if len(raw) > 2048 {
			t.Fatalf("%s: error body is %d bytes, want a short generic answer", spec.label, len(raw))
		}
	}
}

// TestSecurityPanicReasonDoesNotLeak pins the turn-panic path: the page receives
// one failed turn with the fixed "internal error" reason, no stack, no path and
// no panic text; the full stack is logged server-side only.
func TestSecurityPanicReasonDoesNotLeak(t *testing.T) {
	var log strings.Builder
	server := startApprovalSiteTuned(t, "ask", approvalAnswerDecision, nil,
		func(opts *web.Options) { opts.LogWriter = &log },
		func(_ config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, _ string) web.StartTurn {
			return func(context.Context, web.TurnRequest, event.Sink, interaction.Interactor) turn.Result {
				panic("turn panic: " + securityLeak)
			}
		},
	)
	turnID := server.postTurn("panic me", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	tail := stream.collectUntilClosed()
	if len(tail) < 2 || tail[len(tail)-2].Type != "turn_ended" || tail[len(tail)-1].Type != "stream_closed" {
		t.Fatalf("panic stream tail %v, want turn_ended then stream_closed", frameTypes(tail))
	}
	ended := tail[len(tail)-2]
	var envelope struct {
		Data struct {
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"data"`
	}
	if err := json.Unmarshal(ended.Data, &envelope); err != nil {
		t.Fatalf("decode turn_ended: %v (%s)", err, ended.Data)
	}
	if envelope.Data.Status != "failed" {
		t.Fatalf("panic turn status %q, want failed", envelope.Data.Status)
	}
	if envelope.Data.Reason != "internal error" {
		t.Fatalf("panic turn reason %q, want the fixed internal error", envelope.Data.Reason)
	}
	assertNoLeak(t, ended.Data, "panic reason")
	if !strings.Contains(log.String(), "panic") {
		t.Fatalf("the panic was not logged server-side: %q", log.String())
	}
}

// TestSecurityBodyCapsOnMutatingRoutes is Q2 item 7: every mutating route is
// behind the 1 MiB cap; a huge body is refused (or ignored by a route that
// never reads one) without side effects and without a 5xx.
func TestSecurityBodyCapsOnMutatingRoutes(t *testing.T) {
	// oversized is a VALID JSON body whose text field alone exceeds the 1 MiB cap,
	// so only the cap (not the JSON parser) can reject it: removing the cap makes
	// the turn start and this test fails.
	oversized := func() io.Reader {
		return strings.NewReader(`{"text":"` + strings.Repeat("x", securityBodyCap+1) + `"}`)
	}

	// POST /api/turns: refused, and no turn starts from the truncated body.
	server := startApprovalServerDecision(t, approvalAnswerDecision, testsupport.ContentMessage("never seen"))
	resp := rawSecurityDo(t, server.base, rawSecurityRequest{
		method: http.MethodPost, target: "/api/turns", body: oversized(),
		cookie: securityCookieFromJar(t, server.browser, server.base), contentType: "application/json",
	})
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode < 400 || resp.StatusCode >= 500 {
		t.Fatalf("oversized POST /api/turns: status %d, want 4xx (%s)", resp.StatusCode, raw)
	}
	server.requireNoActiveTurns()

	// POST /api/turns/{id}/answer: refused, and the pending question is still
	// answerable afterwards (the oversized body consumed nothing).
	questionServer := startApprovalServer(t, actWriteTurn()...)
	turnID := questionServer.postTurn("write a file", "")
	stream := questionServer.openEvents()
	defer stream.close()
	_, questionFrame := stream.collectUntilQuestion()
	question := questionFrame.question(t)
	resp = rawSecurityDo(t, questionServer.base, rawSecurityRequest{
		method: http.MethodPost, target: "/api/turns/" + url.PathEscape(turnID) + "/answer",
		body: oversized(), cookie: securityCookieFromJar(t, questionServer.browser, questionServer.base),
		contentType: "application/json",
	})
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode < 400 || resp.StatusCode >= 500 {
		t.Fatalf("oversized answer: status %d, want 4xx (%s)", resp.StatusCode, raw)
	}
	questionServer.answerQuestion(turnID, question.QuestionID, "approve")
	tail := stream.collectUntilClosed()
	assertTurnEnd(t, tail, 0, "finished")

	// POST cancel and POST /api/turns/active/cancel never read a body, so a huge
	// one is not an error, but the request must still stop the turn and 204.
	for _, route := range []struct {
		label  string
		target string
		active bool
	}{
		{"cancel by id", "", false},
		{"cancel active", "/api/turns/active/cancel", true},
	} {
		t.Run(route.label, func(t *testing.T) {
			controlled, ctrl := startControlledServer(t)
			turnID := controlled.postTurn("hold", "")
			select {
			case <-ctrl.started:
			case <-time.After(securityDeadline):
				t.Fatal("the controlled turn never started")
			}
			target := route.target
			if !route.active {
				target = "/api/turns/" + url.PathEscape(turnID) + "/cancel"
			}
			resp := rawSecurityDo(t, controlled.base, rawSecurityRequest{
				method: http.MethodPost, target: target, body: oversized(),
				cookie: securityCookieFromJar(t, controlled.browser, controlled.base),
			})
			resp.Body.Close()
			if resp.StatusCode != http.StatusNoContent {
				t.Fatalf("%s with oversized body: status %d, want 204", route.label, resp.StatusCode)
			}
			// The turn was really stopped: its stream ends with one aborted pair.
			// The release channel is left open so the cancellation path is the one
			// that ends the turn.
			stream := controlled.openEvents()
			defer stream.close()
			assertTurnEnd(t, stream.collectUntilClosed(), 130, "aborted")
		})
	}

	// GET requests are not body-capped by the middleware, but no handler reads
	// them; a huge GET body must not change the answer.
	resp = rawSecurityDo(t, server.base, rawSecurityRequest{
		method: http.MethodGet, target: "/api/bootstrap", body: oversized(),
		cookie: securityCookieFromJar(t, server.browser, server.base),
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET with a huge body: status %d, want 200", resp.StatusCode)
	}
}

// TestSecurityTurnControlIsProcessLocal is Q2 item 10 on the shipped surface:
// only the process that owns the active turn can answer or cancel it; stale and
// unknown ids are refused; a second server sharing the same session store
// cannot control the first process's turn.
func TestSecurityTurnControlIsProcessLocal(t *testing.T) {
	// A controlled turn in process A.
	processA, ctrl := startControlledServer(t)
	turnA := processA.postTurn("turn in A", "")
	select {
	case <-ctrl.started:
	case <-time.After(securityDeadline):
		t.Fatal("the turn never started")
	}
	defer close(ctrl.release)

	// Process A itself refuses a second turn in the SAME session (one active
	// turn per session) and any control aimed at an id that is not the active
	// turn.
	_, firstRaw := processA.postTurnRaw("turn in A", "")
	var firstTurn struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(firstRaw, &firstTurn); err != nil || firstTurn.TurnID == "" || firstTurn.SessionID == "" {
		t.Fatalf("first turn response %s: %v", firstRaw, err)
	}
	turnA = firstTurn.TurnID
	resp := rawSecurityDo(t, processA.base, rawSecurityRequest{
		method: http.MethodPost, target: "/api/turns",
		body:        strings.NewReader(`{"text":"second","session_id":"` + firstTurn.SessionID + `"}`),
		cookie:      securityCookieFromJar(t, processA.browser, processA.base),
		contentType: "application/json",
	})
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second concurrent turn: status %d, want 409 (%s)", resp.StatusCode, raw)
	}
	var apiErr securityAPIError
	if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Code != "busy" {
		t.Fatalf("second concurrent turn body %s", raw)
	}
	for _, spec := range []struct {
		label, method, target, body string
		want                        int
	}{
		{"cancel unknown turn", http.MethodPost, "/api/turns/not-a-turn/cancel", "", http.StatusNotFound},
		{"answer unknown turn", http.MethodPost, "/api/turns/not-a-turn/answer", `{"question_id":"q","decision":"approve"}`, http.StatusBadRequest},
		{"answer stale question of active turn", http.MethodPost, "/api/turns/" + url.PathEscape(turnA) + "/answer", `{"question_id":"not-pending","decision":"approve"}`, http.StatusBadRequest},
	} {
		resp := rawSecurityDo(t, processA.base, rawSecurityRequest{
			method: spec.method, target: spec.target, body: strings.NewReader(spec.body),
			cookie: securityCookieFromJar(t, processA.browser, processA.base), contentType: "application/json",
		})
		resp.Body.Close()
		if resp.StatusCode != spec.want {
			t.Fatalf("%s: status %d, want %d", spec.label, resp.StatusCode, spec.want)
		}
	}

	// A finished turn's id is stale: cancelling or answering it is refused.
	finished := startApprovalServerDecision(t, approvalAnswerDecision, testsupport.ContentMessage("a stored answer"))
	finishedID := finished.postTurn("hello", "")
	stream := finished.openEvents()
	tail := stream.collectUntilClosed()
	stream.close()
	assertTurnEnd(t, tail, 0, "finished")
	resp = rawSecurityDo(t, finished.base, rawSecurityRequest{
		method: http.MethodPost, target: "/api/turns/" + url.PathEscape(finishedID) + "/cancel",
		cookie: securityCookieFromJar(t, finished.browser, finished.base),
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cancel a finished turn: status %d, want 404", resp.StatusCode)
	}
	resp = rawSecurityDo(t, finished.base, rawSecurityRequest{
		method: http.MethodPost, target: "/api/turns/" + url.PathEscape(finishedID) + "/answer",
		body:   strings.NewReader(`{"question_id":"q","decision":"approve"}`),
		cookie: securityCookieFromJar(t, finished.browser, finished.base), contentType: "application/json",
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("answer a finished turn: status %d, want 400", resp.StatusCode)
	}

	// Process B sharing the same session store cannot see, answer or cancel the
	// turn process A owns: the active turn is process-local state.
	memoryBackend := session.NewMemory(session.MemoryOptions{})
	sharedOpts := web.Options{
		Sessions: memoryBackend, CWD: "/tmp/project", Profile: "p", Version: "test", History: "not-saved", Approval: "ask",
		Models: []web.Model{{Name: "main", Model: "test"}}, Token: securityToken,
		StartTurn: securityControlStart(),
	}
	processB, err := web.New(sharedOpts)
	if err != nil {
		t.Fatal(err)
	}
	httptestB := httptest.NewServer(processB.Handler())
	t.Cleanup(httptestB.Close)
	t.Cleanup(processB.Shutdown)
	cookieB := securityExchangeCookie(t, processB, httptestB.URL)
	for _, target := range []string{"/api/turns/" + url.PathEscape(turnA) + "/cancel", "/api/turns/active/cancel"} {
		resp := rawSecurityDo(t, httptestB.URL, rawSecurityRequest{
			method: http.MethodPost, target: target, cookie: cookieB,
		})
		resp.Body.Close()
		if target == "/api/turns/active/cancel" {
			// Idempotent idle stop: B has no active turn of its own, so it answers
			// 204 and cannot touch A's turn.
			if resp.StatusCode != http.StatusNoContent {
				t.Fatalf("process B active cancel: status %d, want 204", resp.StatusCode)
			}
			continue
		}
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("process B cancel A's turn: status %d, want 404", resp.StatusCode)
		}
	}
	resp = rawSecurityDo(t, httptestB.URL, rawSecurityRequest{
		method: http.MethodPost, target: "/api/turns/" + url.PathEscape(turnA) + "/answer",
		body: strings.NewReader(`{"question_id":"q","decision":"approve"}`), cookie: cookieB, contentType: "application/json",
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("process B answer A's turn: status %d, want 400", resp.StatusCode)
	}
	resp = rawSecurityDo(t, httptestB.URL, rawSecurityRequest{
		method: http.MethodGet, target: "/events?turn=" + url.PathEscape(turnA), cookie: cookieB,
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("process B stream A's turn: status %d, want 204", resp.StatusCode)
	}
	// Process A's turn is still running and controllable by A.
	if active := processA.activeTurnFor(turnA); active == nil {
		t.Fatalf("process A lost its turn after B's requests")
	}
}

// securityControlStart is a start that publishes one frame and returns at once,
// so a second process has an idle (but wired) turn endpoint.
func securityControlStart() web.StartTurn {
	return func(_ context.Context, _ web.TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
		sink.Emit(event.TextDelta{Text: "ok"})
		return turn.Result{}
	}
}

// securityExchangeCookie performs the exchange against a real listener and
// returns the issued cookie value.
func securityExchangeCookie(t *testing.T, srv *web.Server, base string) string {
	t.Helper()
	resp := rawSecurityDo(t, base, rawSecurityRequest{method: http.MethodGet, target: "/?token=" + srv.Token()})
	defer resp.Body.Close()
	for _, cookie := range resp.Cookies() {
		if cookie.Name == securityCookieName {
			return cookie.Value
		}
	}
	t.Fatalf("exchange issued no %s cookie", securityCookieName)
	return ""
}

// TestSecuritySSEStreamBounds is Q2 item 11: the stream needs the cookie, unknown
// targets are a bodyless 204, a Last-Event-ID past the ring is clamped instead of
// hanging or replaying, an evicted id gets one context_reset, and Origin is
// checked before the stream opens.
func TestSecuritySSEStreamBounds(t *testing.T) {
	server := startApprovalServerDecision(t, approvalAnswerDecision, testsupport.ContentMessage("a stored answer"))
	cookie := securityCookieFromJar(t, server.browser, server.base)

	// No cookie: 401 JSON.
	resp := rawSecurityDo(t, server.base, rawSecurityRequest{method: http.MethodGet, target: "/events"})
	assertSecurityHeaders(t, resp, "SSE no cookie")
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("SSE without cookie: status %d, want 401", resp.StatusCode)
	}
	assertNoLeak(t, raw, "SSE no cookie")

	// Foreign Origin and foreign Host are refused before a stream opens.
	resp = rawSecurityDo(t, server.base, rawSecurityRequest{method: http.MethodGet, target: "/events", cookie: cookie, origin: "http://evil.example"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("SSE foreign origin: status %d, want 403", resp.StatusCode)
	}
	resp = rawSecurityDo(t, server.base, rawSecurityRequest{method: http.MethodGet, target: "/events", cookie: cookie, host: "evil.example:8080"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("SSE foreign host: status %d, want 403", resp.StatusCode)
	}

	// Unknown targets are a bodyless 204 (no replay of some other turn).
	for _, target := range []string{"/events?turn=unknown", "/events?session=unknown"} {
		resp := rawSecurityDo(t, server.base, rawSecurityRequest{method: http.MethodGet, target: target, cookie: cookie})
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("%s: status %d, want 204", target, resp.StatusCode)
		}
		if len(body) != 0 {
			t.Fatalf("%s: body %q, want empty", target, body)
		}
	}

	// POST /events is refused.
	resp = rawSecurityDo(t, server.base, rawSecurityRequest{method: http.MethodPost, target: "/events", body: strings.NewReader("{}"), cookie: cookie})
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST /events: status %d, want 405", resp.StatusCode)
	}

	// Run one turn to completion, then replay it with impossible Last-Event-ID
	// values. Every read here has the raw client deadline.
	turnID := server.postTurn("hello", "")
	stream := server.openEventsForTurn(turnID)
	frames := stream.collectUntilClosed()
	stream.close()
	if len(frames) < 2 {
		t.Fatalf("short finished turn: %v", frameTypes(frames))
	}

	// A Last-Event-ID past the newest ring id is clamped: 200, no frames, clean
	// EOF (the finished stream closes) instead of a hang or a full replay.
	resp = rawSecurityDo(t, server.base, rawSecurityRequest{
		method: http.MethodGet, target: "/events?turn=" + url.PathEscape(turnID),
		cookie: cookie, lastEventID: "18446744073709551615",
	})
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("read clamped stream: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clamped Last-Event-ID: status %d, want 200", resp.StatusCode)
	}
	if strings.Contains(string(raw), "event:") || strings.Contains(string(raw), "id:") {
		t.Fatalf("clamped Last-Event-ID replayed frames: %q", raw)
	}

	// An overflowing Last-Event-ID parses as the maximum id: it must behave like
	// an id past the ring (200, no frames, clean close), never crash or replay.
	resp = rawSecurityDo(t, server.base, rawSecurityRequest{
		method: http.MethodGet, target: "/events?turn=" + url.PathEscape(turnID),
		cookie: cookie, lastEventID: "99999999999999999999999999999999",
	})
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("overflow Last-Event-ID: status %d, want 200", resp.StatusCode)
	}
	if len(raw) != 0 {
		t.Fatalf("overflow Last-Event-ID replayed frames: %q", raw)
	}

	// A non-numeric Last-Event-ID is treated as no id as well.
	resp = rawSecurityDo(t, server.base, rawSecurityRequest{
		method: http.MethodGet, target: "/events?turn=" + url.PathEscape(turnID),
		cookie: cookie, lastEventID: "not-a-number",
	})
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "event: turn_started") {
		t.Fatalf("non-numeric Last-Event-ID replay: status %d body %q", resp.StatusCode, raw)
	}

	// Ring eviction: a turn publishing more frames than the ring keeps must get
	// exactly one context_reset and then the retained frames, with monotonic ids.
	const flood = ringProbeFrames
	floodServer := startApprovalSiteTuned(t, "ask", approvalActDecision, nil, nil,
		func(_ config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, _ string) web.StartTurn {
			return func(_ context.Context, _ web.TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
				for i := 0; i < flood; i++ {
					sink.Emit(event.TextDelta{Text: "x"})
				}
				return turn.Result{}
			}
		})
	floodTurn := floodServer.postTurn("flood", "")
	floodStream := floodServer.openEventsForTurn(floodTurn)
	floodFrames := floodStream.collectUntilClosed()
	floodStream.close()
	if len(floodFrames) < flood {
		t.Fatalf("flood turn delivered %d frames, want the whole run", len(floodFrames))
	}
	resume := floodServer.openEventsURL(floodServer.base+"/events?turn="+url.QueryEscape(floodTurn), "1")
	defer resume.close()
	first, ok := resume.next()
	if !ok || first.Type != "context_reset" {
		t.Fatalf("evicted Last-Event-ID did not get a context_reset first: %+v", first)
	}
	var reset struct {
		Data struct {
			Reason string `json:"reason"`
		} `json:"data"`
	}
	if err := json.Unmarshal(first.Data, &reset); err != nil || reset.Data.Reason == "" {
		t.Fatalf("context_reset payload %s: %v", first.Data, err)
	}
	previous := 0
	retained := 0
	for {
		frame, ok := resume.next()
		if !ok {
			break
		}
		id, err := strconv.Atoi(frame.ID)
		if err != nil {
			t.Fatalf("retained frame id %q: %v", frame.ID, err)
		}
		if previous != 0 && id != previous+1 {
			t.Fatalf("retained ids not contiguous: %d then %d", previous, id)
		}
		previous = id
		retained++
		if frame.Type == "stream_closed" {
			break
		}
	}
	if retained >= len(floodFrames) {
		t.Fatalf("the ring retained all %d frames; the eviction path was not exercised", retained)
	}
	if retained < flood/2 {
		t.Fatalf("the ring retained only %d of %d frames; the cap looks unbounded", retained, len(floodFrames))
	}
	if firstRetained, err := strconv.Atoi(floodFrames[len(floodFrames)-retained].ID); err != nil || previous < firstRetained {
		t.Fatalf("retained ids %d..%d do not match the tail of the ring", firstRetained, previous)
	}
}

// ringProbeFrames publishes clearly more frames than the ring is expected to
// retain, so the evicted-id replay path is exercised without pinning the exact
// internal ring size.
const ringProbeFrames = 4300

// ---------------------------------------------------------------------------
// WEB-18 R1: startup session ownership/reaping security (Q2 item 10/R1).
// The cleanup may only close a session whose recorded owner is proven dead on
// this host; crafted owner strings, crafted PIDs and foreign hosts must never
// close a live session, cleanup failures must log one generic line with no
// secret, and a reaped session must still be readable as aborted (no data loss).
// ---------------------------------------------------------------------------

// securityDeadPID is a pid that cannot be alive on any host used by these tests.
const securityDeadPID = 1 << 30

// TestSecurityDeadOwnerRuleCannotCloseLiveOrForeignSessions pins the single
// abandonment rule directly: no crafted owner value can make a live local owner
// or a foreign-host row look dead.
func TestSecurityDeadOwnerRuleCannotCloseLiveOrForeignSessions(t *testing.T) {
	me := store.CurrentOwner()
	if me.Host == "" || me.PID <= 0 {
		t.Skip("no process owner identity on this host")
	}
	now := time.Now()
	threshold := session.UnknownOwnerStaleAfter
	fresh := now.Add(-time.Minute)
	stale := now.Add(-48 * time.Hour)
	live := store.Owner{Host: me.Host, PID: me.PID, Start: me.Start}
	cases := []struct {
		label        string
		row          store.Owner
		lastActivity time.Time
		want         bool
	}{
		{"live owner", live, fresh, false},
		{"live owner with old activity", live, stale, false},
		{"live pid with another start marker is a reused pid", store.Owner{Host: me.Host, PID: me.PID, Start: live.Start + "-reused"}, fresh, true},
		{"live pid without a marker", store.Owner{Host: me.Host, PID: me.PID}, fresh, false},
		{"foreign host", store.Owner{Host: "another-host.example", PID: 1}, stale, false},
		{"loopback address is not this host", store.Owner{Host: "127.0.0.1", PID: 1}, stale, false},
		{"host with surrounding whitespace is not this host", store.Owner{Host: " " + me.Host + " ", PID: me.PID, Start: me.Start}, fresh, false},
		{"host with a different case is not this host", store.Owner{Host: strings.ToUpper(me.Host), PID: me.PID, Start: me.Start}, fresh, false},
		{"SQL-shaped host is a foreign host", store.Owner{Host: securityLeak, PID: 1}, stale, false},
		{"unknown owner, fresh activity", store.Owner{}, fresh, false},
		{"unknown owner, exactly at the threshold", store.Owner{}, now.Add(-threshold), false},
		{"unknown owner, older than the threshold", store.Owner{}, now.Add(-threshold - time.Second), true},
		{"dead same-host pid", store.Owner{Host: me.Host, PID: securityDeadPID}, fresh, true},
		{"dead same-host pid with a stale marker", store.Owner{Host: me.Host, PID: securityDeadPID, Start: "boot:1"}, fresh, true},
		{"invalid negative pid cannot claim a live row", store.Owner{Host: me.Host, PID: -1}, fresh, true},
		{"zero pid cannot claim a live row", store.Owner{Host: me.Host, PID: 0}, fresh, true},
	}
	for _, tc := range cases {
		if got := store.IsAbandoned(me, tc.row, tc.lastActivity, now, threshold); got != tc.want {
			t.Fatalf("%s: abandoned=%v, want %v (row %+v)", tc.label, got, tc.want, tc.row)
		}
	}

	// A cleanup running under another identity (another host / another process
	// that is not the recorded owner) must never judge our host's rows.
	other := store.Owner{Host: "another-host.example", PID: me.PID, Start: me.Start}
	if store.IsAbandoned(other, live, fresh, now, threshold) {
		t.Fatal("a foreign cleanup identity marked a live local session abandoned")
	}
	if threshold <= 0 {
		t.Fatal("the unknown-owner threshold is not positive")
	}
}

// cleanupStub is a session service whose cleanup call a test controls.
type cleanupStub struct {
	session.Service
	calls  int
	closed int64
	err    error
}

func (s *cleanupStub) CloseDeadOwnedSessions(context.Context, store.Owner, time.Duration) (int64, error) {
	s.calls++
	return s.closed, s.err
}

// TestSecurityCleanupFailuresLogOneGenericLine pins the startup cleanup's error
// handling: one line, no store error, no secret; and no cleanup call at all when
// the process has no owner identity (tests/embedders).
func TestSecurityCleanupFailuresLogOneGenericLine(t *testing.T) {
	me := store.CurrentOwner()

	// Store failure: swallowed, one generic line, no leak.
	var log strings.Builder
	failing := &cleanupStub{err: fmt.Errorf("%s", securityLeak)}
	srv, err := web.New(web.Options{Sessions: failing, CWD: "/tmp/project", Profile: "p", Owner: me, LogWriter: &log})
	if err != nil {
		t.Fatal(err)
	}
	if closed := srv.ReapDeadSessions(context.Background()); closed != 0 {
		t.Fatalf("cleanup error reported %d closed sessions, want 0", closed)
	}
	if failing.calls != 1 {
		t.Fatalf("cleanup ran %d times, want once", failing.calls)
	}
	wantLine := "konsolai: session cleanup skipped: store error\n"
	if got := log.String(); got != wantLine {
		t.Fatalf("cleanup error log %q, want exactly %q", got, wantLine)
	}
	assertNoLeak(t, []byte(log.String()), "cleanup error log")

	// Success: one line with the count.
	log.Reset()
	succeeding := &cleanupStub{closed: 2}
	srv, err = web.New(web.Options{Sessions: succeeding, CWD: "/tmp/project", Profile: "p", Owner: me, LogWriter: &log})
	if err != nil {
		t.Fatal(err)
	}
	if closed := srv.ReapDeadSessions(context.Background()); closed != 2 {
		t.Fatalf("cleanup closed %d, want 2", closed)
	}
	wantLine = "konsolai: closed 2 session(s) left active by a dead process\n"
	if got := log.String(); got != wantLine {
		t.Fatalf("cleanup success log %q, want exactly %q", got, wantLine)
	}

	// No owner identity: no cleanup call and no log.
	log.Reset()
	noOwner := &cleanupStub{closed: 3}
	srv, err = web.New(web.Options{Sessions: noOwner, CWD: "/tmp/project", Profile: "p", LogWriter: &log})
	if err != nil {
		t.Fatal(err)
	}
	if closed := srv.ReapDeadSessions(context.Background()); closed != 0 || noOwner.calls != 0 {
		t.Fatalf("cleanup without an owner ran: closed=%d calls=%d", closed, noOwner.calls)
	}
	if log.Len() != 0 {
		t.Fatalf("cleanup without an owner logged %q", log.String())
	}

	// No session service: a no-op, not a panic.
	empty, err := web.New(web.Options{CWD: "/tmp/project", Profile: "p", Owner: me})
	if err != nil {
		t.Fatal(err)
	}
	if closed := empty.ReapDeadSessions(context.Background()); closed != 0 {
		t.Fatalf("cleanup without a session service closed %d", closed)
	}
}

// TestSecurityReapedSessionPageShowsAbortedWithoutDataLoss proves the page side:
// after the startup cleanup closes a dead owner's session, the session detail is
// still served (as aborted) with its stored messages, so a reaped turn loses no
// history.
func TestSecurityReapedSessionPageShowsAbortedWithoutDataLoss(t *testing.T) {
	me := store.CurrentOwner()
	if me.Host == "" || me.PID <= 0 {
		t.Skip("no process owner identity on this host")
	}
	svc := session.NewMemory(session.MemoryOptions{})
	var log strings.Builder
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: "/tmp/project", Profile: "p", Version: "test", History: "not-saved",
		Owner: me, LogWriter: &log,
	})
	if err != nil {
		t.Fatal(err)
	}
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, httpSrv.URL)

	ctx := context.Background()
	id, err := svc.CreateSession(ctx, store.NewSession{
		Profile: "p", CWD: "/tmp/project", Mode: "answer", Model: "test", Title: "reaped turn",
	})
	if err != nil {
		t.Fatalf("seed session: %v", err)
	}
	seq, err := svc.NextSeq(ctx, id)
	if err != nil {
		t.Fatalf("next seq: %v", err)
	}
	if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: "user", Content: "keep this history"}); err != nil {
		t.Fatalf("seed message: %v", err)
	}
	if err := svc.SetSessionOwner(ctx, id, store.Owner{Host: me.Host, PID: securityDeadPID}); err != nil {
		t.Fatalf("set dead owner: %v", err)
	}
	if closed := srv.ReapDeadSessions(ctx); closed < 1 {
		t.Fatalf("startup cleanup closed %d sessions, want at least the dead one", closed)
	}
	row, err := svc.SessionByID(ctx, id)
	if err != nil || row.Status != "aborted" {
		t.Fatalf("reaped session status %q err=%v, want aborted", row.Status, err)
	}

	resp, err := browser.Get(httpSrv.URL + "/api/sessions/" + url.PathEscape(id))
	if err != nil {
		t.Fatalf("get reaped session: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read reaped session: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get reaped session: status %d body %s", resp.StatusCode, raw)
	}
	assertNoLeak(t, raw, "reaped session detail")
	var detail struct {
		Status   string `json:"status"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatalf("decode reaped session: %v (%s)", err, raw)
	}
	if detail.Status != "aborted" {
		t.Fatalf("reaped session page status %q, want aborted", detail.Status)
	}
	found := false
	for _, message := range detail.Messages {
		if message.Role == "user" && message.Content == "keep this history" {
			found = true
		}
	}
	if !found {
		t.Fatalf("reaped session lost its stored message: %s", raw)
	}
	if !strings.Contains(log.String(), "closed 1 session(s) left active by a dead process") {
		t.Fatalf("cleanup log %q does not name the closed session(s)", log.String())
	}
}

// TestSecurityPostgresCleanupCannotCloseLiveOrForeignSessions replays the
// adversarial owner matrix against the real Postgres store: only the provably
// dead local owner is closed, crafted foreign/crafted-live-looking rows are
// kept, and the reaped session still serves its messages.
func TestSecurityPostgresCleanupCannotCloseLiveOrForeignSessions(t *testing.T) {
	databaseURL := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set; run scripts/test-db.sh up")
	}
	me := store.CurrentOwner()
	if me.Host == "" || me.PID <= 0 {
		t.Skip("no process owner identity on this host")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(st.Close)
	svc := session.NewPostgres(st)

	profile := e2eUniqueName("q2-owner")
	dir := t.TempDir()
	// Every row this test creates is deleted when it ends, also when it fails:
	// owned active rows left behind would pile up in the shared test database.
	var seeded []string
	t.Cleanup(func() {
		for _, id := range seeded {
			if _, err := svc.DeleteSession(context.Background(), profile, id); err != nil {
				t.Logf("cleanup of session %s: %v", id, err)
			}
		}
	})
	seed := func(t *testing.T, title string, owner store.Owner) string {
		t.Helper()
		id, err := svc.CreateSession(ctx, store.NewSession{
			Profile: profile, CWD: dir, Mode: "answer", Model: "test", Title: title,
		})
		if err != nil {
			t.Fatalf("seed %q: %v", title, err)
		}
		seeded = append(seeded, id)
		seq, err := svc.NextSeq(ctx, id)
		if err != nil {
			t.Fatalf("seed %q seq: %v", title, err)
		}
		if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: "user", Content: "keep " + title}); err != nil {
			t.Fatalf("seed %q message: %v", title, err)
		}
		if err := svc.SetSessionOwner(ctx, id, owner); err != nil {
			t.Fatalf("seed %q owner: %v", title, err)
		}
		return id
	}
	dead := seed(t, "dead owner", store.Owner{Host: me.Host, PID: securityDeadPID})
	live := seed(t, "live owner", me)
	foreign := seed(t, "foreign owner", store.Owner{Host: "another-host.example", PID: 1})
	spoofLive := seed(t, "spoofed live pid", store.Owner{Host: me.Host, PID: me.PID})
	sqlHost := seed(t, "sql-shaped host", store.Owner{Host: securityLeak, PID: 1})

	// The cleanup scans a bounded number of rows per call; loop until the dead
	// row is reached so this test cannot depend on unrelated test rows.
	reaped := false
	for attempt := 0; attempt < 40; attempt++ {
		if _, err := svc.CloseDeadOwnedSessions(ctx, me, session.UnknownOwnerStaleAfter); err != nil {
			t.Fatalf("cleanup attempt %d: %v", attempt, err)
		}
		row, err := svc.SessionByID(ctx, dead)
		if err != nil {
			t.Fatalf("read dead row: %v", err)
		}
		if row.Status == "aborted" {
			reaped = true
			break
		}
	}
	if !reaped {
		t.Fatal("the provably dead owner's session was never reaped")
	}
	want := map[string]string{live: "active", foreign: "active", spoofLive: "active", sqlHost: "active"}
	for id, status := range want {
		row, err := svc.SessionByID(ctx, id)
		if err != nil {
			t.Fatalf("read session %s: %v", id, err)
		}
		if row.Status != status {
			t.Fatalf("session %s status %q, want %q", id, row.Status, status)
		}
	}
	msgs, err := svc.LoadMessages(ctx, dead)
	if err != nil {
		t.Fatalf("load reaped messages: %v", err)
	}
	found := false
	for _, message := range msgs {
		if message.Content == "keep dead owner" {
			found = true
		}
	}
	if !found {
		t.Fatal("the reaped session lost its stored message")
	}

	// The page over the Postgres service reads the reaped row as aborted and
	// never exposes the ownership columns (the crafted SQL-shaped host included).
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: dir, Profile: profile, Version: "test", History: "saved", Approval: "ask",
	})
	if err != nil {
		t.Fatal(err)
	}
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, httpSrv.URL)
	resp, err := browser.Get(httpSrv.URL + "/api/sessions/" + url.PathEscape(dead))
	if err != nil {
		t.Fatalf("get reaped pg session: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read reaped pg session: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get reaped pg session: status %d body %s", resp.StatusCode, raw)
	}
	assertNoLeak(t, raw, "reaped pg session detail")
	var detail struct {
		Status   string `json:"status"`
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatalf("decode reaped pg session: %v", err)
	}
	if detail.Status != "aborted" {
		t.Fatalf("reaped pg session status %q, want aborted", detail.Status)
	}
	hasMessage := false
	for _, message := range detail.Messages {
		if message.Content == "keep dead owner" {
			hasMessage = true
		}
	}
	if !hasMessage {
		t.Fatalf("reaped pg session lost its message: %s", raw)
	}
}

// ---------------------------------------------------------------------------
// WEB-18 H: page command API and session history security (Q2 items 8, 9).
// Commands may only run Data-class neutral commands, never a shell/tool/model
// turn or an interactive/TerminalOnly command; delete/rename/clear can only be
// reached by their own method with the cookie, never by GET and never by the
// model; every new error is a fixed generic message with no store leak.
// ---------------------------------------------------------------------------

// securityCommandOptions wires the real command registry over one session
// service exactly as the entry point must: discarded writers and the
// non-interactive refusing interactor (a command question can never block).
func securityCommandOptions(t *testing.T, svc session.Service) *web.CommandsOptions {
	t.Helper()
	cwd := t.TempDir()
	env := &commands.Env{
		Profile: config.Profile{Name: "web-approval"}, Cwd: cwd, Version: "test",
		Mem: memory.NewGuardService(svc, nil), Out: io.Discard, Err: io.Discard,
		Interactor: interaction.NewNonInteractive(false),
	}
	return &web.CommandsOptions{
		Registry: commands.Default(),
		Env:      func(context.Context) *commands.Env { return env },
	}
}

// securityStartCommandSite builds the real web server with the command API
// wired and the history routes registered.
func securityStartCommandSite(t *testing.T) *approvalServer {
	t.Helper()
	return startApprovalSiteTuned(t, "ask", approvalActDecision, nil,
		func(opts *web.Options) { opts.Commands = securityCommandOptions(t, opts.Sessions) }, nil)
}

// securityGetJSON performs one authenticated GET and decodes the JSON body.
func securityDoJSON(t *testing.T, site *approvalServer, method, target string, body string) (int, []byte) {
	t.Helper()
	spec := rawSecurityRequest{
		method: method, target: target,
		cookie: securityCookieFromJar(t, site.browser, site.base),
	}
	if body != "" {
		spec.body = strings.NewReader(body)
		spec.contentType = "application/json"
	}
	resp := rawSecurityDo(t, site.base, spec)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s %s: read body: %v", method, target, err)
	}
	return resp.StatusCode, raw
}

// securitySessionIDs lists the stored session ids in the page's order.
func securitySessionIDs(t *testing.T, site *approvalServer) []string {
	t.Helper()
	status, raw := securityDoJSON(t, site, http.MethodGet, "/api/sessions", "")
	if status != http.StatusOK {
		t.Fatalf("GET /api/sessions: status %d %s", status, raw)
	}
	var body struct {
		Projects []struct {
			Sessions []struct {
				ID string `json:"id"`
			} `json:"sessions"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode sessions: %v (%s)", err, raw)
	}
	var ids []string
	for _, project := range body.Projects {
		for _, row := range project.Sessions {
			ids = append(ids, row.ID)
		}
	}
	return ids
}

// TestSecurityCommandAPIRunsOnlyDataClass is Q2 item 8: the page command API
// lists every command but runs only Data-class neutral commands; interactive,
// TerminalOnly, shell-ish, tool-ish and unknown names are refused with no side
// effect, and the terminal-intent /history delete/clear forms auto-refuse.
func TestSecurityCommandAPIRunsOnlyDataClass(t *testing.T) {
	site := securityStartCommandSite(t)
	if _, err := site.sessions.CreateSession(context.Background(), store.NewSession{
		Profile: "web-approval", CWD: site.projectDir, Mode: "answer", Model: "test", Title: "stored session",
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	sess := site.sessions
	_ = sess
	before := securitySessionIDs(t, site)

	// The listing carries the documented split and marks data runnable.
	status, raw := securityDoJSON(t, site, http.MethodGet, "/api/commands", "")
	if status != http.StatusOK {
		t.Fatalf("GET /api/commands: status %d %s", status, raw)
	}
	var listing struct {
		Commands []struct {
			Name      string `json:"name"`
			Summary   string `json:"summary"`
			ArgsUsage string `json:"args_usage"`
			Class     string `json:"class"`
			Runnable  bool   `json:"runnable"`
		} `json:"commands"`
	}
	if err := json.Unmarshal(raw, &listing); err != nil {
		t.Fatalf("decode commands: %v (%s)", err, raw)
	}
	classes := map[string]int{}
	byName := map[string]bool{}
	for _, row := range listing.Commands {
		classes[row.Class]++
		byName[row.Name] = row.Runnable
		if row.Runnable && row.Class != "data" {
			t.Fatalf("runnable command %q has class %q", row.Name, row.Class)
		}
		if row.Name == "" || row.Summary == "" {
			t.Fatalf("command row %+v has no name/summary", row)
		}
	}
	if classes["data"] != 20 || classes["interactive"] != 9 || classes["terminal_only"] != 11 {
		t.Fatalf("command classes %+v, want 20/9/11", classes)
	}
	if !byName["history"] || byName["set"] || byName["exit"] {
		t.Fatalf("runnable flags: history=%v set=%v exit=%v", byName["history"], byName["set"], byName["exit"])
	}

	// interactive and TerminalOnly commands are refused, never executed.
	for _, name := range []string{"set", "resume", "clear", "exit", "cd"} {
		status, raw := securityDoJSON(t, site, http.MethodPost, "/api/commands/run", `{"name":"`+name+`"}`)
		if status != http.StatusForbidden {
			t.Fatalf("run %q: status %d, want 403 (%s)", name, status, raw)
		}
		var apiErr securityAPIError
		if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Code != "forbidden" ||
			apiErr.Error.Message != "command is not runnable from the web page" {
			t.Fatalf("run %q: body %s", name, raw)
		}
	}

	// No shell/tool/model/session-management path is reachable by name.
	for _, name := range []string{
		"shell", "bash", "sh", "run_shell", "write_file", "read_file",
		"delete_session", "rename_session", "clear_history", "clear sessions", "turn",
		"postgres", "'; DROP TABLE sessions; --", securityLeak,
	} {
		status, raw := securityDoJSON(t, site, http.MethodPost, "/api/commands/run", `{"name":`+strconv.Quote(name)+`}`)
		if status != http.StatusBadRequest {
			t.Fatalf("run %q: status %d, want 400 (%s)", name, status, raw)
		}
		var apiErr securityAPIError
		if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Code != "bad_request" || apiErr.Error.Message != "unknown command" {
			t.Fatalf("run %q: body %s", name, raw)
		}
		assertNoLeak(t, raw, "unknown command "+name)
	}

	// The terminal-intent /history delete/clear forms are Data-class, but the
	// web env's non-interactive interactor auto-refuses them: nothing is deleted.
	if len(before) == 0 {
		t.Fatalf("no stored session to protect")
	}
	target := before[0]
	status, raw = securityDoJSON(t, site, http.MethodPost, "/api/commands/run",
		`{"name":"history","args":["delete","`+target+`"]}`)
	if status >= 500 {
		t.Fatalf("history delete form: status %d %s", status, raw)
	}
	assertNoLeak(t, raw, "history delete form")
	status, raw = securityDoJSON(t, site, http.MethodPost, "/api/commands/run",
		`{"name":"history","args":["clear","--all"]}`)
	if status >= 500 {
		t.Fatalf("history clear form: status %d %s", status, raw)
	}
	assertNoLeak(t, raw, "history clear form")
	if ids := securitySessionIDs(t, site); len(ids) == 0 || !containsString(ids, target) {
		t.Fatalf("the web command deleted a session: before %v after %v", before, ids)
	}

	// A malformed body is the fixed contract message, not a decode echo.
	status, raw = securityDoJSON(t, site, http.MethodPost, "/api/commands/run", `{`)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid command body: status %d, want 400 (%s)", status, raw)
	}
	var apiErr securityAPIError
	if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Message != "invalid command request" {
		t.Fatalf("invalid command body: %s", raw)
	}
	assertNoLeak(t, raw, "invalid command body")

	// An oversized body is refused before it reaches a command.
	huge := strings.Repeat("x", securityBodyCap+1)
	status, raw = securityDoJSON(t, site, http.MethodPost, "/api/commands/run", `{"name":"history","pad":"`+huge+`"}`)
	if status != http.StatusBadRequest {
		t.Fatalf("oversized command body: status %d, want 400 (%s)", status, raw)
	}
	assertNoLeak(t, raw, "oversized command body")
	if ids := securitySessionIDs(t, site); !containsString(ids, target) {
		t.Fatalf("an oversized command body removed a session: %v", ids)
	}
}

// containsString reports whether a string slice contains value.
func containsString(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}

// TestSecurityCommandAPIIsIdleOnlyAndLeakFree pins the busy guard and the
// failure/error paths: a running turn blocks a command run (409, nothing runs),
// an unwired command API answers 501, a command failure answers the fixed 500
// with no store error in the body, and a wrong method is a JSON 405.
func TestSecurityCommandAPIIsIdleOnlyAndLeakFree(t *testing.T) {
	// Busy: the controlled turn owns the process, so a data command cannot run.
	ctrl := &controlledStart{started: make(chan struct{}, 1), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseCtrl := func() { releaseOnce.Do(func() { close(ctrl.release) }) }
	t.Cleanup(releaseCtrl)
	site := startApprovalSiteTuned(t, "ask", approvalActDecision, nil,
		func(opts *web.Options) { opts.Commands = securityCommandOptions(t, opts.Sessions) },
		func(_ config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, _ string) web.StartTurn {
			return ctrl.start()
		})
	site.postTurn("hold the process", "")
	select {
	case <-ctrl.started:
	case <-time.After(securityDeadline):
		t.Fatal("the controlled turn never started")
	}
	status, raw := securityDoJSON(t, site, http.MethodPost, "/api/commands/run", `{"name":"history"}`)
	if status != http.StatusConflict {
		t.Fatalf("command run during a turn: status %d, want 409 (%s)", status, raw)
	}
	var apiErr securityAPIError
	if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Code != "busy" ||
		apiErr.Error.Message != "a turn is active in this process; stop it before running a command" {
		t.Fatalf("command run during a turn: %s", raw)
	}
	// The listing itself stays available while the turn runs.
	if status, raw := securityDoJSON(t, site, http.MethodGet, "/api/commands", ""); status != http.StatusOK {
		t.Fatalf("GET /api/commands during a turn: status %d (%s)", status, raw)
	}
	postEmpty(t, site, "/api/turns/active/cancel")
	releaseCtrl()

	// Unwired: both routes answer 501 with the documented generic message.
	bare := startApprovalServerDecision(t, approvalAnswerDecision)
	for _, spec := range []struct{ method, target string }{
		{http.MethodGet, "/api/commands"},
		{http.MethodPost, "/api/commands/run"},
	} {
		status, raw := securityDoJSON(t, bare, spec.method, spec.target, `{"name":"history"}`)
		if status != http.StatusNotImplemented {
			t.Fatalf("%s %s unwired: status %d, want 501 (%s)", spec.method, spec.target, status, raw)
		}
		if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Code != "internal" ||
			apiErr.Error.Message != "commands are not wired in this adapter yet" {
			t.Fatalf("%s %s unwired: %s", spec.method, spec.target, raw)
		}
	}

	// Wrong methods answer JSON 405, never the mux's text 404.
	for _, spec := range []struct{ method, target string }{
		{http.MethodPut, "/api/commands"},
		{http.MethodDelete, "/api/commands"},
		{http.MethodGet, "/api/commands/run"},
	} {
		status, raw := securityDoJSON(t, bare, spec.method, spec.target, "")
		if status != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s: status %d, want 405 (%s)", spec.method, spec.target, status, raw)
		}
	}

	// A failing data command is the fixed 500, nothing else.
	failing := commands.New(commands.Command{
		Name: "failing", Summary: "always fails",
		RunResult: func(context.Context, *commands.Env, []string) (result.Result, error) {
			return result.Result{}, fmt.Errorf("%s", securityLeak)
		},
	})
	brokenSite := startApprovalSiteTuned(t, "ask", approvalActDecision, nil,
		func(opts *web.Options) {
			cwd := t.TempDir()
			env := &commands.Env{
				Profile: config.Profile{Name: "web-approval"}, Cwd: cwd, Version: "test",
				Mem: memory.NewGuardService(opts.Sessions, nil), Out: io.Discard, Err: io.Discard,
				Interactor: interaction.NewNonInteractive(false),
			}
			opts.Commands = &web.CommandsOptions{Registry: failing, Env: func(context.Context) *commands.Env { return env }}
		}, nil)
	status, raw = securityDoJSON(t, brokenSite, http.MethodPost, "/api/commands/run", `{"name":"failing"}`)
	if status != http.StatusInternalServerError {
		t.Fatalf("failing command: status %d, want 500 (%s)", status, raw)
	}
	if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Code != "internal" || apiErr.Error.Message != "command failed" {
		t.Fatalf("failing command body: %s", raw)
	}
	assertNoLeak(t, raw, "failing command body")
}

// TestSecuritySessionHistoryRoutes is Q2 item 9: delete/rename/clear only on
// their own method and cookie, clear metadata never mutates, GET can never
// delete, the owning turn blocks only its own session, facts survive a session
// delete, and every error is a fixed generic message with no store leak.
func TestSecuritySessionHistoryRoutes(t *testing.T) {
	site := securityStartCommandSite(t)
	sess := site.sessions
	ctx := context.Background()
	profile := "web-approval"
	cwd := site.projectDir
	seed := func(t *testing.T, title, dir string) string {
		t.Helper()
		id, err := sess.CreateSession(ctx, store.NewSession{
			Profile: profile, CWD: dir, Mode: "answer", Model: "test", Title: title,
		})
		if err != nil {
			t.Fatalf("seed session %q: %v", title, err)
		}
		return id
	}
	target := seed(t, "delete me", cwd)
	kept := seed(t, "keep me", cwd)

	// GET /api/sessions/clear metadata never mutates anything.
	before := securitySessionIDs(t, site)
	status, raw := securityDoJSON(t, site, http.MethodGet, "/api/sessions/clear", "")
	if status != http.StatusOK {
		t.Fatalf("GET clear metadata: status %d (%s)", status, raw)
	}
	assertNoLeak(t, raw, "clear metadata")
	var meta struct {
		Scopes []struct {
			Scope   string `json:"scope"`
			Confirm string `json:"confirm"`
		} `json:"scopes"`
		IncludeFactsDefault bool   `json:"include_facts_default"`
		Facts               string `json:"facts"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("decode clear metadata: %v (%s)", err, raw)
	}
	if len(meta.Scopes) != 2 || meta.Scopes[0].Scope != "project" || meta.Scopes[0].Confirm != "clear project history" ||
		meta.Scopes[1].Scope != "all" || meta.Scopes[1].Confirm != "clear all history" {
		t.Fatalf("clear scopes %+v", meta.Scopes)
	}
	if meta.IncludeFactsDefault || meta.Facts == "" {
		t.Fatalf("clear metadata defaults %+v", meta)
	}
	if after := securitySessionIDs(t, site); len(after) != len(before) || !containsString(after, target) {
		t.Fatalf("GET clear metadata mutated history: before %v after %v", before, after)
	}

	// GET on the delete/rename routes is not a mutation: PATCH/DELETE only.
	if status, raw := securityDoJSON(t, site, http.MethodGet, "/api/sessions/"+url.PathEscape(target), ""); status != http.StatusOK {
		t.Fatalf("GET detail before delete: status %d (%s)", status, raw)
	}

	// DELETE: unknown and crafted ids are 404, no leak.
	for _, id := range []string{
		"not-a-session",
		url.PathEscape(`'; DROP TABLE sessions; --`),
		strings.Repeat("a", 4096),
		url.PathEscape(securityLeak),
	} {
		status, raw := securityDoJSON(t, site, http.MethodDelete, "/api/sessions/"+id, "")
		if status != http.StatusNotFound {
			t.Fatalf("DELETE crafted id: status %d, want 404 (%s)", status, raw)
		}
		assertNoLeak(t, raw, "DELETE crafted id")
		if len(raw) > 2048 {
			t.Fatalf("DELETE crafted id: error body is %d bytes, want a short generic answer", len(raw))
		}
	}

	// PATCH: validation messages, only one session's title changes.
	for _, spec := range []struct {
		label, body string
		wantStatus  int
		wantMessage string
	}{
		{"missing title", `{}`, http.StatusBadRequest, "invalid title request"},
		{"non-string title", `{"title":5}`, http.StatusBadRequest, "invalid title request"},
		{"invalid json", `{`, http.StatusBadRequest, "invalid title request"},
		{"empty title", `{"title":"   "}`, http.StatusBadRequest, "title is required (1-120 characters)"},
		{"control-only title", `{"title":"\u0000\u0001\u0002"}`, http.StatusBadRequest, "title is required (1-120 characters)"},
		{"too long title", `{"title":"` + strings.Repeat("a", 121) + `"}`, http.StatusBadRequest, "title is too long (max 120 characters)"},
	} {
		status, raw := securityDoJSON(t, site, http.MethodPatch, "/api/sessions/"+url.PathEscape(target), spec.body)
		if status != spec.wantStatus {
			t.Fatalf("PATCH %s: status %d, want %d (%s)", spec.label, status, spec.wantStatus, raw)
		}
		var apiErr securityAPIError
		if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Message != spec.wantMessage {
			t.Fatalf("PATCH %s: body %s, want message %q", spec.label, raw, spec.wantMessage)
		}
		assertNoLeak(t, raw, "PATCH "+spec.label)
	}
	status, raw = securityDoJSON(t, site, http.MethodPatch, "/api/sessions/"+url.PathEscape(target), `{"title":"  \u0000 My  Title \t "}`)
	if status != http.StatusOK {
		t.Fatalf("PATCH normalized title: status %d (%s)", status, raw)
	}
	var renamed struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal(raw, &renamed); err != nil || renamed.ID != target || renamed.Title != "My  Title" {
		t.Fatalf("PATCH normalized title body %s", raw)
	}
	row, err := sess.SessionByID(ctx, target)
	if err != nil || row.Title != "My  Title" {
		t.Fatalf("stored title %q err=%v", row.Title, err)
	}
	if row, err := sess.SessionByID(ctx, kept); err != nil || row.Title != "keep me" {
		t.Fatalf("PATCH changed another session's title: %q err=%v", row.Title, err)
	}
	if status, raw := securityDoJSON(t, site, http.MethodPatch, "/api/sessions/not-a-session", `{"title":"x"}`); status != http.StatusNotFound {
		t.Fatalf("PATCH unknown id: status %d (%s)", status, raw)
	}
	if status, raw := securityDoJSON(t, site, http.MethodPatch, "/api/sessions/"+url.PathEscape(securityLeak), `{"title":"x"}`); status != http.StatusNotFound {
		t.Fatalf("PATCH crafted id: status %d (%s)", status, raw)
	}

	// DELETE removes that session only; facts are never deleted by a session
	// delete; a second delete is 404.
	if _, err := sess.AddUserFact(ctx, profile, "a fact that must survive", "test"); err != nil {
		t.Fatalf("seed user fact: %v", err)
	}
	if status, raw := securityDoJSON(t, site, http.MethodDelete, "/api/sessions/"+url.PathEscape(target), ""); status != http.StatusNoContent {
		t.Fatalf("DELETE session: status %d (%s)", status, raw)
	}
	if _, err := sess.SessionByID(ctx, target); err == nil {
		t.Fatal("deleted session is still readable")
	}
	if row, err := sess.SessionByID(ctx, kept); err != nil || row.Status == "" {
		t.Fatalf("DELETE removed another session: %v", err)
	}
	userFacts, _, err := sess.ListFacts(ctx, profile, nil)
	if err != nil {
		t.Fatalf("list facts: %v", err)
	}
	foundFact := false
	for _, fact := range userFacts {
		if fact.Fact == "a fact that must survive" {
			foundFact = true
		}
	}
	if !foundFact {
		t.Fatal("deleting a session deleted its profile facts")
	}
	if status, _ := securityDoJSON(t, site, http.MethodDelete, "/api/sessions/"+url.PathEscape(target), ""); status != http.StatusNotFound {
		t.Fatalf("second DELETE: status %d, want 404", status)
	}

	// Clear validation: exact scope set and exact confirm phrases.
	for _, spec := range []struct {
		label string
		body  string
		want  string
	}{
		{"invalid body", `{`, "invalid clear request"},
		{"bad scope", `{"scope":"everything","confirm":"clear all history"}`, `scope must be "project" or "all"`},
		{"wrong confirm", `{"scope":"project","confirm":"clear project"}`, `confirmation phrase does not match; type "clear project history"`},
		{"case-sensitive confirm", `{"scope":"project","confirm":"Clear Project History"}`, `confirmation phrase does not match; type "clear project history"`},
	} {
		status, raw := securityDoJSON(t, site, http.MethodPost, "/api/sessions/clear", spec.body)
		if status != http.StatusBadRequest {
			t.Fatalf("clear %s: status %d, want 400 (%s)", spec.label, status, raw)
		}
		var apiErr securityAPIError
		if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Message != spec.want {
			t.Fatalf("clear %s: body %s, want %q", spec.label, raw, spec.want)
		}
		assertNoLeak(t, raw, "clear "+spec.label)
	}

	// Clear project keeps another directory's sessions (the sessions-list
	// project rule) and facts by default; the confirm phrase is trimmed.
	otherDir := seed(t, "other project", "/tmp/another-project")
	status, raw = securityDoJSON(t, site, http.MethodPost, "/api/sessions/clear",
		`{"scope":"project","confirm":"  clear project history  "}`)
	if status != http.StatusOK {
		t.Fatalf("clear project: status %d (%s)", status, raw)
	}
	assertNoLeak(t, raw, "clear project")
	if _, err := sess.SessionByID(ctx, kept); err == nil {
		t.Fatal("clear project kept a session in the configured project")
	}
	if _, err := sess.SessionByID(ctx, otherDir); err != nil {
		t.Fatalf("clear project removed a session from another project: %v", err)
	}
	userFacts, _, err = sess.ListFacts(ctx, profile, nil)
	if err != nil {
		t.Fatalf("list facts after clear: %v", err)
	}
	if len(userFacts) == 0 {
		t.Fatal("clear project deleted user facts without include_facts")
	}

	// Clear all only clears the configured profile: another profile's sessions
	// survive, and include_facts=false keeps the profile facts.
	otherProfileID, err := sess.CreateSession(ctx, store.NewSession{
		Profile: "another-profile", CWD: cwd, Mode: "answer", Model: "test", Title: "other profile",
	})
	if err != nil {
		t.Fatalf("seed other profile: %v", err)
	}
	status, raw = securityDoJSON(t, site, http.MethodPost, "/api/sessions/clear",
		`{"scope":"all","confirm":"clear all history"}`)
	if status != http.StatusOK {
		t.Fatalf("clear all: status %d (%s)", status, raw)
	}
	assertNoLeak(t, raw, "clear all")
	if _, err := sess.SessionByID(ctx, otherProfileID); err != nil {
		t.Fatalf("clear all removed another profile's session: %v", err)
	}
	userFacts, _, err = sess.ListFacts(ctx, profile, nil)
	if err != nil {
		t.Fatalf("list facts after clear all: %v", err)
	}
	if len(userFacts) == 0 {
		t.Fatal("clear all deleted profile facts without include_facts")
	}

	// A running turn makes clear a 409; after Stop the same clear succeeds.
	ctrl := &controlledStart{started: make(chan struct{}, 1), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseCtrl := func() { releaseOnce.Do(func() { close(ctrl.release) }) }
	t.Cleanup(releaseCtrl)
	busySite := startApprovalSiteTuned(t, "ask", approvalActDecision, nil, nil,
		func(_ config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, _ string) web.StartTurn {
			return ctrl.start()
		})
	busySite.postTurn("hold the process", "")
	select {
	case <-ctrl.started:
	case <-time.After(securityDeadline):
		t.Fatal("the controlled turn never started")
	}
	status, raw = securityDoJSON(t, busySite, http.MethodPost, "/api/sessions/clear",
		`{"scope":"project","confirm":"clear project history"}`)
	if status != http.StatusConflict {
		t.Fatalf("clear during a turn: status %d, want 409 (%s)", status, raw)
	}
	var apiErr securityAPIError
	if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Message != "a turn is active in this process; stop it before clearing history" {
		t.Fatalf("clear during a turn: %s", raw)
	}
	postEmpty(t, busySite, "/api/turns/active/cancel")
	releaseCtrl()
	// Stop answers before the turn has ended.
	for end := time.Now().Add(securityDeadline); len(busySite.getActiveTurns()) > 0 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	status, raw = securityDoJSON(t, busySite, http.MethodPost, "/api/sessions/clear",
		`{"scope":"project","confirm":"clear project history"}`)
	if status != http.StatusOK {
		t.Fatalf("clear after Stop: status %d (%s)", status, raw)
	}

	// Body caps: oversized clear and rename bodies are refused before the store.
	bodyTarget := seed(t, "body cap target", cwd)
	huge := strings.Repeat("x", securityBodyCap+1)
	if status, raw := securityDoJSON(t, site, http.MethodPost, "/api/sessions/clear",
		`{"scope":"project","confirm":"clear project history","pad":"`+huge+`"}`); status != http.StatusBadRequest {
		t.Fatalf("oversized clear body: status %d, want 400 (%s)", status, raw)
	}
	if status, raw := securityDoJSON(t, site, http.MethodPatch, "/api/sessions/"+url.PathEscape(bodyTarget),
		`{"title":"`+huge+`"}`); status != http.StatusBadRequest {
		t.Fatalf("oversized rename body: status %d, want 400 (%s)", status, raw)
	}
	if row, err := sess.SessionByID(ctx, bodyTarget); err != nil || row.Title != "body cap target" {
		t.Fatalf("oversized rename changed the title: %q err=%v", row.Title, err)
	}
}

// ---------------------------------------------------------------------------
// WEB-18 R2: bounded session detail paging security (Q2 follow-up). The page
// passes opaque limit/before query parameters; they are validated before any
// store call, they can only shrink the bounded response (never raise a cap),
// they never change stored rows, and every failure is a fixed generic message.
// ---------------------------------------------------------------------------

// pagingFailSessions fails only the bounded message page load, with the
// secret-shaped error, to pin the 500 redaction on the detail route.
type pagingFailSessions struct {
	session.Service
	err error
}

func (f pagingFailSessions) LoadMessagesPage(context.Context, string, int, int) ([]store.Message, bool, error) {
	return nil, false, f.err
}

// pagingDetail is the decoded bounded session detail response.
type pagingDetail struct {
	HasMore    bool    `json:"has_more"`
	NextCursor *string `json:"next_cursor"`
	Messages   []struct {
		Seq              int    `json:"seq"`
		Role             string `json:"role"`
		Content          string `json:"content"`
		ContentTruncated bool   `json:"content_truncated"`
		ContentBytes     int    `json:"content_bytes"`
	} `json:"messages"`
	Actions []struct {
		Seq             int    `json:"seq"`
		Output          string `json:"output"`
		OutputTruncated bool   `json:"output_truncated"`
		OutputBytes     int    `json:"output_bytes"`
	} `json:"actions"`
	FileChanges []struct {
		Path          string `json:"path"`
		Diff          string `json:"diff"`
		DiffTruncated bool   `json:"diff_truncated"`
		DiffBytes     int    `json:"diff_bytes"`
	} `json:"file_changes"`
}

// securityShortBody truncates a body for a failure message: a paged detail can
// carry megabytes of intentionally capped content.
func securityShortBody(raw []byte) string {
	if len(raw) <= 400 {
		return string(raw)
	}
	return string(raw[:400]) + "…"
}

// decodePagingDetail GETs one bounded detail path and decodes it.
func decodePagingDetail(t *testing.T, site *approvalServer, path string) pagingDetail {
	t.Helper()
	status, raw := securityDoJSON(t, site, http.MethodGet, path, "")
	if status != http.StatusOK {
		t.Fatalf("GET %s: status %d (%s)", path, status, securityShortBody(raw))
	}
	var detail pagingDetail
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatalf("decode %s: %v (%s)", path, err, securityShortBody(raw))
	}
	return detail
}

// seedPagingSession stores one in-memory session with n messages plus one huge
// tool message and 120 file changes (one with a huge diff).
func seedSecurityPagingSession(t *testing.T, site *approvalServer, n int) (sessionID string, bigToolContent, bigDiff string) {
	t.Helper()
	svc := site.sessions
	ctx := context.Background()
	id, err := svc.CreateSession(ctx, store.NewSession{
		Profile: "web-approval", CWD: site.projectDir, Mode: "answer", Model: "test", Title: "paged session",
	})
	if err != nil {
		t.Fatalf("seed paging session: %v", err)
	}
	for index := 0; index < n; index++ {
		seq, err := svc.NextSeq(ctx, id)
		if err != nil {
			t.Fatalf("seed message seq: %v", err)
		}
		role := "user"
		if index%2 == 1 {
			role = "assistant"
		}
		if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: role, Content: fmt.Sprintf("message %d", index+1)}); err != nil {
			t.Fatalf("seed message: %v", err)
		}
	}
	bigToolContent = strings.Repeat("tool-output ", 900) // ~10.8 KiB, above the 8 KiB cap
	seq, err := svc.NextSeq(ctx, id)
	if err != nil {
		t.Fatalf("seed tool seq: %v", err)
	}
	if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: "tool", Content: bigToolContent}); err != nil {
		t.Fatalf("seed tool message: %v", err)
	}
	bigDiff = "diff --git a/big b/big\n" + strings.Repeat("+added line\n", 6000) // above the 64 KiB cap
	for index := 1; index <= 120; index++ {
		diff := "diff --git a/small b/small\n+small\n"
		if index == 40 {
			diff = bigDiff
		}
		if err := svc.RecordFileChange(ctx, store.FileChangeIn{
			SessionID: id, Seq: index, Path: fmt.Sprintf("file-%03d.txt", index),
			AfterHash: "after", Diff: diff,
		}); err != nil {
			t.Fatalf("seed file change %d: %v", index, err)
		}
	}
	return id, bigToolContent, bigDiff
}

// TestSecuritySessionPagingValidation pins the query validation: only positive
// integers for limit (clamped above the maximum) and a previously issued cursor
// for before; every other value is a fixed 400 bad_request, before any store
// call, with no SQL or store text echoed.
func TestSecuritySessionPagingValidation(t *testing.T) {
	site := securityStartCommandSite(t)
	id, _, _ := seedSecurityPagingSession(t, site, 6)
	base := "/api/sessions/" + url.PathEscape(id)

	// The first page: bounded page size, a cursor for the older page.
	page1 := decodePagingDetail(t, site, base+"?limit=2")
	if len(page1.Messages) != 2 || !page1.HasMore || page1.NextCursor == nil || *page1.NextCursor == "" {
		t.Fatalf("page1 messages=%d has_more=%v cursor=%v", len(page1.Messages), page1.HasMore, page1.NextCursor)
	}
	// The next page is strictly older and never overlaps the first.
	page2 := decodePagingDetail(t, site, base+"?limit=2&before="+url.QueryEscape(*page1.NextCursor))
	if len(page2.Messages) == 0 {
		t.Fatal("page2 is empty")
	}
	page1Seqs := map[int]struct{}{}
	for _, message := range page1.Messages {
		page1Seqs[message.Seq] = struct{}{}
	}
	for _, message := range page2.Messages {
		if _, overlap := page1Seqs[message.Seq]; overlap {
			t.Fatalf("message seq %d appears on both pages", message.Seq)
		}
	}
	if page2.Messages[len(page2.Messages)-1].Seq >= page1.Messages[0].Seq {
		t.Fatalf("page2 is not older than page1: %d..%d vs %d..%d",
			page2.Messages[0].Seq, page2.Messages[len(page2.Messages)-1].Seq,
			page1.Messages[0].Seq, page1.Messages[len(page1.Messages)-1].Seq)
	}

	// Walk every page: all messages appear exactly once and the walk terminates.
	seen := map[int]int{}
	cursor := ""
	for page := 0; page < 20; page++ {
		path := base + "?limit=2"
		if cursor != "" {
			path += "&before=" + url.QueryEscape(cursor)
		}
		detail := decodePagingDetail(t, site, path)
		if len(detail.Messages) == 0 {
			break
		}
		for _, message := range detail.Messages {
			seen[message.Seq]++
		}
		if !detail.HasMore || detail.NextCursor == nil || *detail.NextCursor == cursor {
			break
		}
		cursor = *detail.NextCursor
	}
	if len(seen) != 7 {
		t.Fatalf("paged walk saw %d distinct messages, want all 7: %v", len(seen), seen)
	}
	for seq, count := range seen {
		if count != 1 {
			t.Fatalf("message seq %d appeared %d times in the paged walk", seq, count)
		}
	}

	// Invalid limit values are fixed 400 bad_request answers.
	for _, limit := range []string{"0", "-1", "abc", "1.5", " ", "9e3", "0x10"} {
		status, raw := securityDoJSON(t, site, http.MethodGet, base+"?limit="+url.QueryEscape(limit), "")
		if status != http.StatusBadRequest {
			t.Fatalf("limit %q: status %d, want 400 (%s)", limit, status, raw)
		}
		var apiErr securityAPIError
		if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Code != "bad_request" || apiErr.Error.Message != "invalid limit" {
			t.Fatalf("limit %q: body %s, want bad_request/invalid limit", limit, raw)
		}
		assertNoLeak(t, raw, "invalid limit")
	}
	// Invalid cursors are fixed 400 bad_request answers too, even SQL-shaped.
	for _, cursor := range []string{
		"not-a-cursor", "%%%", "!!!", "m:12", "bTox!", "=",
		securityLeak,
		strings.Repeat("a", 4096),
	} {
		status, raw := securityDoJSON(t, site, http.MethodGet, base+"?before="+url.QueryEscape(cursor), "")
		if status != http.StatusBadRequest {
			t.Fatalf("cursor %q: status %d, want 400 (%s)", cursor, status, securityShortBody(raw))
		}
		var apiErr securityAPIError
		if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Code != "bad_request" || apiErr.Error.Message != "invalid cursor" {
			t.Fatalf("cursor %q: body %s, want bad_request/invalid cursor", cursor, securityShortBody(raw))
		}
		assertNoLeak(t, raw, "invalid cursor")
	}
	// A syntactically valid cursor that was never issued is a valid request: the
	// server clamps it against the stored range and never answers a 500 or runs
	// anything with the decoded value.
	neverIssued := base64.RawURLEncoding.EncodeToString([]byte("m:9999"))
	status, raw := securityDoJSON(t, site, http.MethodGet, base+"?limit=2&before="+url.QueryEscape(neverIssued), "")
	if status != http.StatusOK {
		t.Fatalf("never-issued cursor: status %d, want 200 (%s)", status, securityShortBody(raw))
	}
	var older pagingDetail
	if err := json.Unmarshal(raw, &older); err != nil || len(older.Messages) > 2 {
		t.Fatalf("never-issued cursor page is not bounded: %s", securityShortBody(raw))
	}
}

// TestSecuritySessionPagingCapsCannotBeRaised pins the bounded response: query
// parameters cannot raise the message/action/change/diff/content caps, the
// stored rows are unchanged by a capped read, and the failure path is a fixed
// generic 500 with no store leak.
func TestSecuritySessionPagingCapsCannotBeRaised(t *testing.T) {
	site := securityStartCommandSite(t)
	id, bigToolContent, bigDiff := seedSecurityPagingSession(t, site, 6)
	base := "/api/sessions/" + url.PathEscape(id)

	// A huge limit is clamped, not honoured, and extra params are ignored.
	detail := decodePagingDetail(t, site, base+"?limit=100000&actions=99999&file_changes=99999&messages=99999")
	if len(detail.Messages) > 500 {
		t.Fatalf("message page has %d rows, want at most 500", len(detail.Messages))
	}
	if len(detail.Actions) > 200 {
		t.Fatalf("action page has %d rows, want at most 200", len(detail.Actions))
	}
	if len(detail.FileChanges) > 100 {
		t.Fatalf("file change page has %d rows, want at most 100", len(detail.FileChanges))
	}

	// The oversized tool message is capped with its original size recorded.
	foundTool := false
	for _, message := range detail.Messages {
		if message.Role != "tool" {
			continue
		}
		foundTool = true
		if len(message.Content) >= len(bigToolContent) {
			t.Fatalf("tool message was not capped: %d bytes, stored %d", len(message.Content), len(bigToolContent))
		}
		if !message.ContentTruncated || message.ContentBytes != len(bigToolContent) {
			t.Fatalf("tool message cap flags: truncated=%v bytes=%d, want true/%d", message.ContentTruncated, message.ContentBytes, len(bigToolContent))
		}
		if !strings.Contains(message.Content, "truncated") {
			t.Fatalf("capped tool message has no truncation marker: %q", message.Content[len(message.Content)-80:])
		}
	}
	if !foundTool {
		t.Fatalf("the newest message page did not include the tool result")
	}

	// The oversized diff is capped the same way, and the stored row still has
	// the full diff after the capped read (the API view only is capped).
	foundBigDiff := false
	for _, change := range detail.FileChanges {
		if !change.DiffTruncated {
			continue
		}
		foundBigDiff = true
		if len(change.Diff) >= len(bigDiff) {
			t.Fatalf("diff was not capped: %d bytes, stored %d", len(change.Diff), len(bigDiff))
		}
		if change.DiffBytes != len(bigDiff) {
			t.Fatalf("diff cap bytes %d, want %d", change.DiffBytes, len(bigDiff))
		}
		if !strings.Contains(change.Diff, "diff truncated") {
			t.Fatalf("capped diff has no truncation marker")
		}
	}
	if !foundBigDiff {
		t.Fatal("the newest file-change page did not include the oversized diff")
	}
	storedMessages, err := site.sessions.LoadMessages(context.Background(), id)
	if err != nil {
		t.Fatalf("load stored messages: %v", err)
	}
	storedBig := false
	for _, message := range storedMessages {
		if message.Role == "tool" && len(message.Content) == len(bigToolContent) {
			storedBig = true
		}
	}
	if !storedBig {
		t.Fatal("the capped read changed the stored tool message")
	}
	storedChanges, err := site.sessions.ListFileChanges(context.Background(), id)
	if err != nil {
		t.Fatalf("load stored changes: %v", err)
	}
	storedDiff := false
	for _, change := range storedChanges {
		if len(change.Diff) == len(bigDiff) {
			storedDiff = true
		}
	}
	if !storedDiff {
		t.Fatal("the capped read changed the stored diff")
	}

	// The bounded-page read error is a fixed 500 with no store text in the body.
	leaky := pagingFailSessions{Service: site.sessions, err: fmt.Errorf("%s", securityLeak)}
	var log strings.Builder
	broken, err := web.New(web.Options{
		Sessions: leaky, CWD: site.projectDir, Profile: "web-approval", Version: "test",
		History: "saved", Approval: "ask", LogWriter: &log, Token: securityToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	brokenSrv := httptest.NewServer(broken.Handler())
	t.Cleanup(brokenSrv.Close)
	t.Cleanup(broken.Shutdown)
	brokenBrowser := approvalExchange(t, broken, brokenSrv.URL)
	brokenBase := &approvalServer{t: t, base: brokenSrv.URL, browser: brokenBrowser, projectDir: site.projectDir, srv: broken, sessions: site.sessions}
	if status, raw := securityDoJSON(t, brokenBase, http.MethodGet, base, ""); status != http.StatusInternalServerError {
		t.Fatalf("paging store failure: status %d, want 500 (%s)", status, raw)
	} else {
		var apiErr securityAPIError
		if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Code != "internal" || apiErr.Error.Message != "could not load session messages" {
			t.Fatalf("paging store failure body: %s", raw)
		}
		assertNoLeak(t, raw, "paging store failure")
	}

	// Postgres action output caps and the 200-row action bound.
	databaseURL := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if databaseURL == "" {
		return
	}
	ctx := context.Background()
	st, err := store.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(st.Close)
	pgService := session.NewPostgres(st)
	pgID, err := pgService.CreateSession(ctx, store.NewSession{
		Profile: "q2-paging-" + e2eUniqueName("p"), CWD: "/tmp/project", Mode: "answer", Model: "test", Title: "pg paged",
	})
	if err != nil {
		t.Fatalf("seed pg session: %v", err)
	}
	const actionRows = 250
	bigOutput := strings.Repeat("action-output ", 900)
	for index := 1; index <= actionRows; index++ {
		output := "small output"
		if index == actionRows {
			output = bigOutput
		}
		if err := pgService.RecordAction(ctx, store.ActionIn{
			SessionID: pgID, Seq: index, Tool: "read_file", Kind: "readonly", Decision: "auto", Output: output,
		}); err != nil {
			t.Fatalf("seed pg action %d: %v", index, err)
		}
	}
	pgServer, err := web.New(web.Options{
		Sessions: pgService, CWD: "/tmp/project", Profile: "web-approval", Version: "test",
		History: "saved", Approval: "ask", Token: securityToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	pgHTTP := httptest.NewServer(pgServer.Handler())
	t.Cleanup(pgHTTP.Close)
	t.Cleanup(pgServer.Shutdown)
	pgBrowser := approvalExchange(t, pgServer, pgHTTP.URL)
	pgBase := &approvalServer{t: t, base: pgHTTP.URL, browser: pgBrowser, projectDir: "/tmp/project", srv: pgServer, sessions: pgService}
	pgDetail := decodePagingDetail(t, pgBase, "/api/sessions/"+url.PathEscape(pgID)+"?limit=1&actions=99999")
	if len(pgDetail.Actions) > 200 {
		t.Fatalf("pg action page has %d rows, want at most 200", len(pgDetail.Actions))
	}
	storedActions, _, err := pgService.ListActionsPage(ctx, pgID, 250)
	if err != nil || len(storedActions) == 0 {
		t.Fatalf("load stored pg actions: %d err=%v", len(storedActions), err)
	}
	storedBySeq := map[int]string{}
	for _, action := range storedActions {
		storedBySeq[action.Seq] = action.Output
	}
	newest := pgDetail.Actions[len(pgDetail.Actions)-1]
	stored, ok := storedBySeq[newest.Seq]
	if !ok {
		t.Fatalf("action seq %d is not in the store", newest.Seq)
	}
	if len(newest.Output) > len(stored) {
		t.Fatalf("the API showed %d bytes for an action whose stored output is %d bytes", len(newest.Output), len(stored))
	}
	if len(newest.Output) > 8192+128 {
		t.Fatalf("action output is %d bytes, above the 8 KiB cap (plus marker)", len(newest.Output))
	}
	if newest.OutputTruncated && newest.OutputBytes != len(stored) {
		t.Fatalf("action cap bytes %d, want the stored output size %d", newest.OutputBytes, len(stored))
	}
}
