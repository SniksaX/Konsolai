package web

import (
	"net/http"
	"strings"

	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// The settings, models, secrets, profiles and about routes are mounted through
// the package-level feature route seam, so the feature files never edit
// Server.routes.
func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		s.registerConfigRoutes(mux)
	})
}

// ThemeList exports the terminal palettes as bootstrap theme data, amber first.
// The page color values come from the terminal theme definitions.
func ThemeList() []theme.PagePalette {
	return theme.ExportPalettes()
}

// ThemeNames returns the exported palette names in bootstrap order (amber
// first), so a client and the theme object select from the same list.
func ThemeNames() []string {
	palettes := ThemeList()
	names := make([]string, 0, len(palettes))
	for _, palette := range palettes {
		names = append(names, palette.Name)
	}
	return names
}

// ResolveThemeName returns the configured theme when the server exports it, or
// amber (the default brand) when it is empty, unknown or from a newer server.
// config normalizes an invalid ui.theme to amber before the bootstrap reads it;
// this check also covers an unwired/odd config service, so the page never has
// to guess between the exported palettes.
func ResolveThemeName(configured string) string {
	configured = strings.ToLower(strings.TrimSpace(configured))
	for _, palette := range ThemeList() {
		if palette.Name == configured {
			return configured
		}
	}
	return "amber"
}

// bootstrapExtras returns the R9/R11 fields the bootstrap merges: the themes the
// page can apply, the configured current theme and appearance, and the process
// approval mode. theme and appearance have the same {current,options} shape.
func (s *Server) bootstrapExtras() map[string]any {
	appearance := map[string]any{
		"current": "auto",
		"options": []string{"auto", "dark", "light"},
	}
	theme := map[string]any{
		"current": "amber",
		"options": ThemeNames(),
	}
	approval := strings.TrimSpace(s.opts.Approval)
	if approval == "" {
		approval = "ask"
	}
	// Only the wired service is read here: an unwired server (embedders and
	// most tests) must never touch the developer's real config file.
	if wiring := configWiring.Load(); wiring != nil && wiring.Service != nil {
		if cfg, _, err := s.loadConfig(); err == nil {
			if current := strings.TrimSpace(cfg.UI.Appearance); current != "" {
				appearance["current"] = current
			}
			theme["current"] = ResolveThemeName(cfg.UI.Theme)
		}
	}
	return map[string]any{
		"themes":        ThemeList(),
		"theme":         theme,
		"appearance":    appearance,
		"approval_mode": approval,
	}
}
