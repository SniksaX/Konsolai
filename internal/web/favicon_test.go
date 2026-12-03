package web_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// TestFavicon covers the browser's automatic icon request: the real same-origin
// SVG brand icon, behind the same token, cookie, Host and Origin checks and CSP
// headers as every other route. The page only loads after the token exchange,
// so the real request carries the cookie; a cookie-less request stays the same
// 401 as every other route (conservative choice, documented in favicon.go).
func TestFavicon(t *testing.T) {
	server := startApprovalServer(t)

	resp, err := server.browser.Get(server.base + "/favicon.ico")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("favicon with cookie: status %d, want 200", resp.StatusCode)
	}
	if contentType := resp.Header.Get("Content-Type"); contentType != "image/svg+xml" {
		t.Fatalf("favicon content type %q, want image/svg+xml", contentType)
	}
	// The CSP img-src keeps exactly 'self' and data: — the same-origin SVG needs
	// no wider source.
	wantCSP := "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
	if csp := resp.Header.Get("Content-Security-Policy"); csp != wantCSP {
		t.Fatalf("favicon CSP %q, want %q", csp, wantCSP)
	}
	for _, token := range []string{"img-src 'self' data:", "blob:", "https:", "*"} {
		csp := resp.Header.Get("Content-Security-Policy")
		switch token {
		case "img-src 'self' data:":
			if !strings.Contains(csp, token) {
				t.Fatalf("favicon CSP misses %q", token)
			}
		default:
			if strings.Contains(csp, token) {
				t.Fatalf("favicon CSP allows more than documented: %q", token)
			}
		}
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("favicon missing nosniff")
	}
	if resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("favicon missing referrer policy")
	}
	// The icon is the default amber brand drawn from the exported palette, so
	// the test compares against the theme package rather than a copied hex.
	signature := string(body)
	if !strings.HasPrefix(signature, "<svg") || !strings.HasSuffix(signature, "</svg>") {
		t.Fatalf("favicon is not an SVG document: %q", signature)
	}
	palettes := theme.ExportPalettes()
	if len(palettes) == 0 {
		t.Fatal("no exported palettes")
	}
	if accent := palettes[0].Colors[theme.PageAccent]; !strings.Contains(signature, accent) {
		t.Fatalf("favicon does not use the amber accent %s: %q", accent, signature)
	}
	if background := palettes[0].Colors[theme.PageBackground]; !strings.Contains(signature, background) {
		t.Fatalf("favicon does not use the amber background %s: %q", background, signature)
	}
	// WEB-27 P5: the icon carries the REAL Konsolai mark (the banner font's
	// pixel '>' prompt glyph), not the old generic hexagon+plus placeholder.
	for _, want := range []string{`id="konsolai-prompt"`, `data-mark="konsolai-prompt"`, `transform="translate(17 11) scale(3)"`} {
		if !strings.Contains(signature, want) {
			t.Fatalf("favicon misses the brand mark identifier %q: %q", want, signature)
		}
	}
	if got := strings.Count(signature, "<rect"); got < 8 {
		t.Fatalf("favicon mark has %d rects, want at least 8 total", got)
	}
	for _, placeholder := range []string{"M18 30l10 8", "<circle", "hexagon"} {
		if strings.Contains(signature, placeholder) {
			t.Fatalf("favicon still carries the generic placeholder %q", placeholder)
		}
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
