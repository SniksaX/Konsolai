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

// bootstrapExtras returns the R9/R11 fields the bootstrap merges: the themes the
// page can apply, the configured appearance, and the process approval mode.
func (s *Server) bootstrapExtras() map[string]any {
	appearance := map[string]any{
		"current": "auto",
		"options": []string{"auto", "dark", "light"},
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
		}
	}
	return map[string]any{
		"themes":        ThemeList(),
		"appearance":    appearance,
		"approval_mode": approval,
	}
}
