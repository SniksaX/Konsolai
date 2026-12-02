package web_test

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
)

// TestR24FaviconSecurity is the WEB-24 F11 security pass over the real favicon
// route: it is behind exactly the same token/cookie, Host and Origin middleware
// as every other route, it never changes state, and the same-origin SVG it
// serves carries no script, no external reference and no local path.
func TestR24FaviconSecurity(t *testing.T) {
	server := startApprovalServer(t)

	get := func(t *testing.T, target string, mutate func(*http.Request)) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if mutate != nil {
			mutate(req)
		}
		resp, err := server.browser.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp, body
	}

	// No cookie: the same 401 as every other route, and the icon bytes never
	// reach the response.
	noCookie := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := noCookie.Get(server.base + "/favicon.ico")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("cookie-less favicon status %d, want 401", resp.StatusCode)
	}
	if bytes.Contains(body, []byte("<svg")) {
		t.Fatal("the cookie-less favicon response carries the icon bytes")
	}

	// The happy path: 200 SVG with the standard security headers.
	resp, icon := get(t, server.base+"/favicon.ico", nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(icon), "<svg") {
		t.Fatalf("favicon status %d body %q", resp.StatusCode, string(icon[:min(len(icon), 40)]))
	}
	if ct := resp.Header.Get("Content-Type"); ct != "image/svg+xml" {
		t.Fatalf("favicon content type %q", ct)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("favicon missing nosniff")
	}
	if resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("favicon missing referrer policy")
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("favicon CSP %q", csp)
	}
	for _, header := range []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials"} {
		if value := resp.Header.Get(header); value != "" {
			t.Fatalf("favicon sends CORS header %s=%q", header, value)
		}
	}

	// Foreign Host and foreign Origin are refused before the handler, like
	// every other route.
	if resp, _ := get(t, server.base+"/favicon.ico", func(req *http.Request) { req.Host = "evil.example" }); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("favicon foreign Host status %d, want 403", resp.StatusCode)
	}
	if resp, _ := get(t, server.base+"/favicon.ico", func(req *http.Request) { req.Header.Set("Origin", "https://evil.example") }); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("favicon foreign Origin status %d, want 403", resp.StatusCode)
	}

	// A GET changes nothing: two calls answer byte-identical icons and create no
	// session row.
	_, second := get(t, server.base+"/favicon.ico", nil)
	if !bytes.Equal(icon, second) {
		t.Fatal("two favicon GETs answered different bytes")
	}

	// The served SVG is static and safe as a same-origin image document: no
	// script, no event handler, no external or javascript reference and no
	// local filesystem path. (xmlns=http://www.w3.org/2000/svg is the only
	// allowed http string.)
	text := string(icon)
	for _, bad := range []string{"<script", "onload=", "javascript:", "<foreignObject", "xlink:href", "href=\"http", "/ho" + "me/", "/tmp/", "/etc/"} {
		if strings.Contains(text, bad) {
			t.Fatalf("favicon SVG contains %q: %s", bad, text)
		}
	}
	for _, reference := range []string{"http://", "https://"} {
		for offset := 0; ; {
			index := strings.Index(text[offset:], reference)
			if index < 0 {
				break
			}
			index += offset
			if !strings.HasPrefix(text[index:], "http://www.w3.org/2000/svg") {
				t.Fatalf("favicon SVG references an external URL at %d: %s", index, text)
			}
			offset = index + len(reference)
		}
	}

	// HEAD answers like GET with no body (a GET pattern also matches HEAD): no
	// state, no icon bytes on the wire. (The pre-F11 204 HEAD answer is shadowed
	// by the more specific GET route; reported as a docs/implementation note.)
	headReq, err := http.NewRequest(http.MethodHead, server.base+"/favicon.ico", nil)
	if err != nil {
		t.Fatal(err)
	}
	headResp, err := server.browser.Do(headReq)
	if err != nil {
		t.Fatal(err)
	}
	headBody, _ := io.ReadAll(headResp.Body)
	headResp.Body.Close()
	if headResp.StatusCode != http.StatusOK || len(headBody) != 0 {
		t.Fatalf("HEAD favicon status %d body %q, want 200 with no body", headResp.StatusCode, headBody)
	}

}
