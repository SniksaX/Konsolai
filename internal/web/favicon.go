package web

import (
	"fmt"
	"net/http"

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

// faviconMarkCells is the real Konsolai pixel ">" prompt glyph, the same 5x7
// cell grid used by the terminal banner font (internal/banner/banner.go for '>')
// and the left glyph of docs/assets/konsolai-header.svg. The tab badge in the
// page carries the same data-mark identifier.
const faviconMarkCells = `<rect x="0" y="0" width="2" height="2"/>` +
	`<rect x="2" y="2" width="2" height="2"/>` +
	`<rect x="4" y="4" width="2" height="2"/>` +
	`<rect x="6" y="6" width="2" height="2"/>` +
	`<rect x="4" y="8" width="2" height="2"/>` +
	`<rect x="2" y="10" width="2" height="2"/>` +
	`<rect x="0" y="12" width="2" height="2"/>`

// faviconSVG is the icon template: a rounded terminal plate drawn from the
// exported palette, carrying the real pixel-prompt Konsolai mark (never the old
// generic hexagon+plus placeholder). The 64x64 viewBox keeps the bytes small
// for the browser's automatic request and renders crisply at 16/32 px.
const faviconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" role="img" aria-label="Konsolai">` +
	`<rect x="2" y="2" width="60" height="60" rx="14" fill="%s"/>` +
	`<rect x="2" y="2" width="60" height="16" rx="14" fill="%s"/>` +
	`<rect x="2" y="10" width="60" height="8" fill="%s"/>` +
	`<g id="konsolai-prompt" data-mark="konsolai-prompt" transform="translate(17 11) scale(3)" fill="%s">` +
	faviconMarkCells +
	`</g>` +
	`<rect x="6" y="54" width="52" height="4" rx="2" fill="%s"/>` +
	`</svg>`

// brandFaviconSVG renders the icon from the terminal palette definitions so the
// brand colours are the amber palette's, not a copy of them.
func brandFaviconSVG() []byte {
	palettes := theme.ExportPalettes()
	background, banner, accent, foreground := "#111111", "#333333", "#f59e0b", "#f5f5f5"
	if len(palettes) > 0 {
		amber := palettes[0] // amber first is the palette contract
		pick := func(name, fallback string) string {
			if color := amber.Colors[name]; color != "" {
				return color
			}
			return fallback
		}
		background = pick(theme.PageBackground, background)
		banner = pick(theme.PageBannerTop, banner)
		accent = pick(theme.PageAccent, accent)
		foreground = pick(theme.PageForeground, foreground)
	}
	return []byte(fmt.Sprintf(faviconSVG, background, banner, banner, accent, foreground))
}

// brandFavicon answers GET /favicon.ico with the embedded SVG.
func (s *Server) brandFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(brandFaviconSVG())
}
