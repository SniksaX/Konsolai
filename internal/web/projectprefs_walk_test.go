package web_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// Middleware walk for the F4 project-preference routes (an independent file so
// the shared walk test and other tracks' files stay untouched). It proves the
// whole chain for GET /api/project-prefs and both PUT routes:
//
//	no key -> 401, never a handler answer;
//	forged key -> 401;
//	foreign Host -> 403 before the key check;
//	foreign Origin -> 403 for reads and writes;
//	state-changing method without Origin -> 403 (CSRF);
//	key + matching loopback Origin -> reaches the handler (no auth block);
//	CSP/nosniff/referrer headers on every answer.
func TestProjectPrefsMiddlewareWalk(t *testing.T) {
	fixture := newSecurityFixture(t)
	foreignOrigin := "http://evil.example"
	routes := []struct {
		method string
		target string
		body   io.Reader
	}{
		{http.MethodGet, "/api/project-prefs", nil},
		{http.MethodPut, "/api/project-prefs", strings.NewReader(`{}`)},
		{http.MethodPut, "/api/project-prefs/order", strings.NewReader(`{}`)},
	}
	for _, route := range routes {
		label := route.method + " " + route.target
		// A body is consumed by the first request, so rebuild it per attempt.
		body := func() io.Reader {
			if route.body == nil {
				return nil
			}
			if route.method == http.MethodGet {
				return nil
			}
			if route.target == "/api/project-prefs/order" {
				return strings.NewReader(`{}`)
			}
			return strings.NewReader(`{}`)
		}

		// 1. No credential at all.
		resp := fixture.do(route.method, route.target, body(), nil)
		assertSecurityHeaders(t, resp, label+" no key")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s without key: %d, want 401", label, resp.StatusCode)
		}
		if got := decodeSecurityError(t, resp, label+" no key"); got.Error.Code != "unauthorized" {
			t.Fatalf("%s without key: error code %q", label, got.Error.Code)
		}
		resp.Body.Close()

		// 2. A syntactically valid but never-issued key.
		resp = fixture.do(route.method, route.target, body(), securityKeyValue(strings.Repeat("ab", 32)))
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s forged key: %d, want 401", label, resp.StatusCode)
		}
		resp.Body.Close()

		// 3. Foreign Host: 403 before the key check.
		resp = fixture.do(route.method, route.target, body(), func(req *http.Request) {
			req.Host = "evil.example:8080"
		})
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s foreign host: %d, want 403", label, resp.StatusCode)
		}
		resp.Body.Close()

		// 4. Issued key + foreign Origin: 403 for every method.
		resp = fixture.do(route.method, route.target, body(), func(req *http.Request) {
			fixture.withKey(req)
			req.Header.Set("Origin", foreignOrigin)
		})
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s foreign origin: %d, want 403", label, resp.StatusCode)
		}
		resp.Body.Close()

		if route.method != http.MethodGet {
			// 5. Key, no Origin: the strict CSRF rule refuses the mutation.
			resp = fixture.doWithoutOrigin(route.method, route.target, body(), fixture.withKey)
			assertSecurityHeaders(t, resp, label+" no origin")
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("%s without Origin: %d, want 403", label, resp.StatusCode)
			}
			if got := decodeSecurityError(t, resp, label+" no origin"); got.Error.Message != "origin header is required" {
				t.Fatalf("%s without Origin: message %q", label, got.Error.Message)
			}
			resp.Body.Close()
		}

		// 6. Key + loopback Origin reaches the handler: never an auth refusal.
		resp = fixture.do(route.method, route.target, body(), fixture.withKey)
		assertSecurityHeaders(t, resp, label+" same origin")
		switch {
		case route.method == http.MethodGet:
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("%s with key: %d, want 200", label, resp.StatusCode)
			}
		case route.target == "/api/project-prefs/order":
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("%s with key: %d, want the handler's 400", label, resp.StatusCode)
			}
		default:
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("%s with key: %d, want the handler's 400", label, resp.StatusCode)
			}
		}
		resp.Body.Close()
	}
}
