package web

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/SniksaX/Konsolai/internal/banner"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// F11: the browser's automatic icon request now answers a real same-origin SVG
// icon instead of 204. The icon is the page's default amber brand, built from
// the same terminal palette data the bootstrap exports (always palette 0, amber,
// by definition of theme.ExportPalettes), so the tab icon can never drift from
// the palette. The route is registered through the package-level extraRoutes
// seam as the method-specific GET pattern: it is more specific than the base
// non-method /favicon.ico registration in server.go, so it wins for GET without
// editing that file, and the base route keeps the historical HEAD answer.
//
// The route stays behind the standard middleware: the page only loads after the
// token exchange has set the cookie, so the real browser request always carries
// it; a cookie-less request stays the same 401 as every other API/asset route,
// and the Host/Origin checks are unchanged. The CSP is already the documented
// `img-src 'self' data:`, which covers this same-origin SVG, and the response
// keeps the middleware's nosniff/referrer headers.
func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /favicon.ico", s.brandFavicon)
	})
}

// faviconMarkCells renders the real Konsolai brand mark as 2x2 SVG cells: it is
// the K of the terminal KONSOLAI wordmark (banner.Glyph('K')), the same 5x7 grid
// the React BrandMark and the tab badge use. Never a hand-copied shape: the
// favicon cannot drift from the wordmark because its geometry IS the banner
// font's K rows.
func faviconMarkCells() string {
	rows, ok := banner.Glyph('K')
	if !ok {
		return ""
	}
	var cells strings.Builder
	for y, row := range rows {
		for x, cell := range row {
			if cell == '1' {
				fmt.Fprintf(&cells, `<rect x="%d" y="%d" width="2" height="2"/>`, x*2, y*2)
			}
		}
	}
	return cells.String()
}

// faviconSVG is the icon template: a rounded terminal plate drawn from the
// exported palette, carrying the K wordmark mark (never the old generic
// hexagon+plus placeholder or the old '>' prompt). The 64x64 viewBox keeps the
// bytes small for the browser's automatic request and renders crisply at
// 16/32 px; the 10x14 mark grid is scaled uniformly by 3.
const faviconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" role="img" aria-label="Konsolai">` +
	`<rect x="2" y="2" width="60" height="60" rx="14" fill="%s"/>` +
	`<rect x="2" y="2" width="60" height="16" rx="14" fill="%s"/>` +
	`<rect x="2" y="10" width="60" height="8" fill="%s"/>` +
	`<g id="konsolai-k" data-mark="konsolai-k" transform="translate(17 11) scale(3)" fill="%s">%s</g>` +
	`<rect x="6" y="54" width="52" height="4" rx="2" fill="%s"/>` +
	`</svg>`

// brandFaviconSVG renders the icon from the terminal palette definitions so the
// brand colours are the amber palette's, not a copy of them.
func brandFaviconSVG() []byte {
	palettes := theme.ExportPalettes()
	background, plate, accent, foreground := "#111111", "#333333", "#f59e0b", "#f5f5f5"
	if len(palettes) > 0 {
		amber := palettes[0] // amber first is the palette contract
		pick := func(name, fallback string) string {
			if color := amber.Colors[name]; color != "" {
				return color
			}
			return fallback
		}
		background = pick(theme.PageBackground, background)
		plate = pick(theme.PageBannerTop, plate)
		accent = pick(theme.PageAccent, accent)
		foreground = pick(theme.PageForeground, foreground)
	}
	return []byte(fmt.Sprintf(faviconSVG, background, plate, plate, accent, faviconMarkCells(), foreground))
}

// brandFavicon answers GET /favicon.ico with the embedded SVG.
func (s *Server) brandFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(brandFaviconSVG())
}
