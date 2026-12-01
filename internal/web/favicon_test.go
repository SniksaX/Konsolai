package web_test

import (
	"net/http"
	"strings"
	"testing"
)

// TestFavicon covers the browser's automatic icon request: a tiny answer that
// goes through the same token, cookie, Host and Origin checks and CSP headers
// as every other route.
func TestFavicon(t *testing.T) {
	server := startApprovalServer(t)

	resp, err := server.browser.Get(server.base + "/favicon.ico")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("favicon with cookie: status %d, want 204", resp.StatusCode)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("favicon CSP %q", csp)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("favicon missing nosniff")
	}

	// No cookie: the same 401 contract as every API path.
	noCookie := &http.Client{}
	resp, err = noCookie.Get(server.base + "/favicon.ico")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("favicon without cookie: status %d, want 401", resp.StatusCode)
	}

	// A bad Origin or Host is refused before the asset answer.
	req, err := http.NewRequest(http.MethodGet, server.base+"/favicon.ico", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "http://evil.example")
	resp, err = server.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("favicon bad origin: status %d, want 403", resp.StatusCode)
	}
	req, err = http.NewRequest(http.MethodGet, server.base+"/favicon.ico", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "evil.example:8080"
	resp, err = server.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("favicon bad host: status %d, want 403", resp.StatusCode)
	}
}
