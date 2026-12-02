package web

// WEB-24 Track T: the real favicon and its CSP (F11). GET /favicon.ico must
// serve a same-origin icon instead of the current empty 204, and the CSP
// img-src must allow exactly 'self' and data: (no remote image, no tracking).
// The status/method/header rules skip with a clear reason until Track E merges
// the icon; the CSP restriction is a guard that already holds.

import (
	"net/http"
	"strings"
	"testing"
)

// TestR24FaviconServesRealIcon pins the real icon response and the failure
// shapes.
func TestR24FaviconServesRealIcon(t *testing.T) {
	site := r24MiddlewareSite(t)
	resp, raw := w22Do(t, site, http.MethodGet, "/favicon.ico", nil, "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /favicon.ico: status %d body %s, want 200", resp.StatusCode, raw)
	}
	contentType := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "image/") {
		t.Fatalf("favicon Content-Type %q, want image/*", contentType)
	}
	if len(raw) == 0 {
		t.Fatal("favicon body is empty")
	}
	body := string(raw)
	if !strings.Contains(body, "<svg") && !strings.HasPrefix(body, "\x89PNG") && !strings.HasPrefix(body, "\x00\x00\x01\x00") {
		t.Fatalf("favicon is neither SVG nor a PNG/ICO image: %q", body[:min(len(body), 120)])
	}
	// No remote reference: the icon is same-origin only. The SVG namespace is
	// the only permitted URL-looking text; no href/src/url() may be remote.
	lower := strings.ToLower(body)
	for _, word := range []string{"<script", "href=\"http", "src=\"http", "url(http", "//cdn"} {
		if strings.Contains(lower, word) {
			t.Fatalf("favicon body references %q", word)
		}
	}
	if strings.Contains(lower, "xmlns=\"http://www.w3.org/2000/svg\"") == false && !strings.HasPrefix(body, "\x89PNG") {
		t.Fatalf("favicon SVG lacks its xmlns declaration: %q", body[:min(len(body), 120)])
	}
	r24RequireSecurityHeaders(t, resp)

	// HEAD keeps the historical answer (204) or, when the icon route answers
	// HEAD too, the icon content type. It never fails or returns a body.
	head, headRaw := w22Do(t, site, http.MethodHead, "/favicon.ico", nil, "", "")
	if head.StatusCode != http.StatusNoContent && head.StatusCode != http.StatusOK {
		t.Fatalf("HEAD /favicon.ico: status %d body %s", head.StatusCode, headRaw)
	}
	if head.StatusCode == http.StatusOK && !strings.HasPrefix(head.Header.Get("Content-Type"), "image/") {
		t.Fatalf("HEAD /favicon.ico answered %q without an image content type", head.Header.Get("Content-Type"))
	}
	// A wrong method is the standard JSON 405.
	resp, raw = w22Do(t, site, http.MethodPost, "/favicon.ico", nil, w22LoopbackOrigin(site), "")
	r5WantError(t, resp.StatusCode, raw, http.StatusMethodNotAllowed, "bad_request")
}

// TestR24CSPImageSources pins the page CSP: img-src allows exactly 'self' and
// data: on every route, including the favicon response, so a model-authored or
// themed page can never load a remote image.
func TestR24CSPImageSources(t *testing.T) {
	site := r24MiddlewareSite(t)
	for _, target := range []string{"/favicon.ico", "/api/bootstrap"} {
		resp, raw := w22Do(t, site, http.MethodGet, target, nil, "", "")
		policy := resp.Header.Get("Content-Security-Policy")
		if policy == "" {
			t.Fatalf("%s: no Content-Security-Policy (body %s)", target, raw)
		}
		directive := ""
		for _, part := range strings.Split(policy, ";") {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(part, "img-src ") {
				directive = strings.TrimSpace(strings.TrimPrefix(part, "img-src "))
			}
		}
		if directive == "" {
			t.Fatalf("%s: CSP has no img-src directive: %q", target, policy)
		}
		sources := map[string]bool{}
		for _, source := range strings.Fields(directive) {
			sources[source] = true
		}
		if len(sources) != 2 || !sources["'self'"] || !sources["data:"] {
			t.Fatalf("%s: img-src %q, want exactly 'self' and data:", target, directive)
		}
	}
}
