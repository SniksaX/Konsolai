package web_test

import (
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/banner"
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
	wantCSP := "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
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
	if brandEnd := palettes[0].Colors[theme.PageBannerBottom]; !strings.Contains(signature, brandEnd) {
		t.Fatalf("favicon does not use the amber brand end %s: %q", brandEnd, signature)
	}
	if foreground := palettes[0].Colors[theme.PageForeground]; !strings.Contains(signature, foreground) {
		t.Fatalf("favicon does not use the amber foreground %s: %q", foreground, signature)
	}
	// WEB-28 Q5: the icon carries the K of the terminal KONSOLAI wordmark
	// (banner font K rows), not the old '>' prompt glyph or the old generic
	// hexagon+plus placeholder.
	for _, want := range []string{`id="konsolai-k"`, `data-mark="konsolai-k"`, `viewBox="0 0 64 64"`} {
		if !strings.Contains(signature, want) {
			t.Fatalf("favicon misses the brand mark identifier %q: %q", want, signature)
		}
	}
	if got := strings.Count(signature, "<rect"); got < 8 {
		t.Fatalf("favicon mark has %d rects, want at least 8 total", got)
	}
	for _, placeholder := range []string{"M18 30l10 8", "<circle", "hexagon", `data-mark="konsolai-prompt"`} {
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

// faviconMarkRect is one parsed mark cell from the SVG.
type faviconMarkRect struct {
	x, y, width, height int
}

// parseFaviconMarkCells parses the 2x2 cells inside the favicon's mark group.
func parseFaviconMarkCells(t *testing.T, svg string) []faviconMarkRect {
	t.Helper()
	start := strings.Index(svg, `id="konsolai-k"`)
	if start < 0 {
		t.Fatalf("favicon has no konsolai-k mark group: %q", svg)
	}
	end := strings.Index(svg[start:], "</g>")
	if end < 0 {
		t.Fatalf("favicon mark group is not closed")
	}
	group := svg[start : start+end]
	var cells []faviconMarkRect
	for _, match := range strings.Split(group, "<rect ")[1:] {
		cell := faviconMarkRect{}
		for _, field := range []struct {
			name string
			dst  *int
		}{{"x", &cell.x}, {"y", &cell.y}, {"width", &cell.width}, {"height", &cell.height}} {
			value := attribute(match, field.name)
			number, err := strconv.Atoi(value)
			if err != nil {
				t.Fatalf("mark rect %s=%q is not a number: %v", field.name, value, err)
			}
			*field.dst = number
		}
		cells = append(cells, cell)
	}
	return cells
}

func attribute(tag, name string) string {
	prefix := name + `="`
	start := strings.Index(tag, prefix)
	if start < 0 {
		return ""
	}
	rest := tag[start+len(prefix):]
	end := strings.Index(rest, `"`)
	if end < 0 {
		return ""
	}
	return rest[:end]
}

// TestFaviconCarriesTheKWordmark is the WEB-28 Q5 contract kept by WEB-29 T4:
// the favicon mark is exactly banner.Glyph('K') on the crisp 64x64 plate, one
// uniform 8x8 cell at (12+x*8, 4+y*8), and none of the old '>' prompt geometry.
func TestFaviconCarriesTheKWordmark(t *testing.T) {
	rows, ok := banner.Glyph('K')
	if !ok {
		t.Fatal("banner.Glyph('K') is missing")
	}
	var want []faviconMarkRect
	for y, row := range rows {
		for x, cell := range row {
			if cell == '1' {
				want = append(want, faviconMarkRect{x: 12 + x*8, y: 4 + y*8, width: 8, height: 8})
			}
		}
	}
	if len(want) != 14 {
		t.Fatalf("banner K glyph has %d cells, want 14", len(want))
	}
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
	svg := string(body)
	cells := parseFaviconMarkCells(t, svg)
	if len(cells) != len(want) {
		t.Fatalf("favicon mark has %d cells, want %d (banner K)", len(cells), len(want))
	}
	for index := range want {
		if cells[index] != want[index] {
			t.Fatalf("favicon cell %d is %+v, want the banner K cell %+v", index, cells[index], want[index])
		}
	}
	// The cells are drawn at their final 8x8 size (no transform): exactly 2px
	// at 16px and 8px at 64px, so the mark stays crisp.
	if strings.Contains(svg, "translate(17 11)") {
		t.Fatalf("favicon still uses the old scaled mark: %q", svg)
	}
	// The old '>' prompt geometry (a 7-cell diagonal) must be rejected.
	oldPrompt := []faviconMarkRect{{0, 0, 2, 2}, {2, 2, 2, 2}, {4, 4, 2, 2}, {6, 6, 2, 2}, {4, 8, 2, 2}, {2, 10, 2, 2}, {0, 12, 2, 2}}
	if len(cells) == len(oldPrompt) {
		same := true
		for index := range oldPrompt {
			if cells[index] != oldPrompt[index] {
				same = false
				break
			}
		}
		if same {
			t.Fatal("favicon still carries the old '>' prompt geometry")
		}
	}
}

// TestFaviconSVGMarkGeometry is the WEB-29 T4 contract: the crisp 64x64 mark —
// rounded plate x2 y2 w60 h60 rx14 and 8x8 K cells at (12+x*8, 4+y*8) built
// from banner.Glyph('K') — is served for both /favicon.ico and /favicon.svg.
func TestFaviconSVGMarkGeometry(t *testing.T) {
	server := startApprovalServer(t)
	rows, ok := banner.Glyph('K')
	if !ok {
		t.Fatal("banner.Glyph('K') is missing")
	}
	for _, path := range []string{"/favicon.ico", "/favicon.svg"} {
		resp, err := server.browser.Get(server.base + path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatalf("%s: read: %v", path, err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d, want 200", path, resp.StatusCode)
		}
		if got := resp.Header.Get("Content-Type"); got != "image/svg+xml" {
			t.Fatalf("%s: content type %q, want image/svg+xml", path, got)
		}
		svg := string(body)
		for _, want := range []string{
			`viewBox="0 0 64 64"`,
			`id="konsolai-k"`,
			`data-mark="konsolai-k"`,
			`<rect x="2" y="2" width="60" height="60" rx="14"`,
			`rotate(140 `,
			`stroke-opacity="0.18"`,
		} {
			if !strings.Contains(svg, want) {
				t.Fatalf("%s: icon misses %q:\n%s", path, want, svg)
			}
		}
		cells := regexp.MustCompile(`<rect x="(\d+)" y="(\d+)" width="8" height="8" shape-rendering="crispEdges"/>`).FindAllStringSubmatch(svg, -1)
		wantCells := 0
		for y, row := range rows {
			for x, cell := range row {
				if cell != '1' {
					continue
				}
				wantCells++
				offsetX, offsetY := 12+x*8, 4+y*8
				found := false
				for _, match := range cells {
					if match[1] == strconv.Itoa(offsetX) && match[2] == strconv.Itoa(offsetY) {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("%s: K cell (%d,%d) missing at offset (%d,%d):\n%s", path, x, y, offsetX, offsetY, svg)
				}
			}
		}
		if len(cells) != wantCells {
			t.Fatalf("%s: %d cells, want %d", path, len(cells), wantCells)
		}
		for _, dead := range []string{"translate(17 11) scale(3)", `width="2" height="2"`} {
			if strings.Contains(svg, dead) {
				t.Fatalf("%s: old mark geometry %q is still present", path, dead)
			}
		}
	}
}
