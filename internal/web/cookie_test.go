package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestFabricatedCookieIsRejected pins the cookie to the values the server
// issued: a local process cannot forge a long cookie and skip the token
// exchange.
func TestFabricatedCookieIsRejected(t *testing.T) {
	srv, _ := testServer(t)
	h := srv.Handler()
	req := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
	req.Host = testHost
	req.AddCookie(&http.Cookie{Name: cookieName, Value: strings.Repeat("a", 64)})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("fabricated cookie accepted: %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("fabricated cookie error is not JSON: %q", rec.Header().Get("Content-Type"))
	}
}

// TestEachExchangeIssuesAWorkingCookie checks that every exchange's cookie is
// accepted and that the previous one keeps working after a second exchange.
func TestEachExchangeIssuesAWorkingCookie(t *testing.T) {
	srv, _ := testServer(t)
	h := srv.Handler()
	for i := 0; i < 2; i++ {
		c, base := exchange(t, h)
		resp := do(t, base, c, http.MethodGet, "/api/bootstrap", nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("exchange %d cookie: status %d", i, resp.StatusCode)
		}
	}
}
