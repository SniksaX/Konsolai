package web

import (
	"context"
	"os"
	"reflect"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// F13 server side: the bootstrap exports the CONFIGURED current theme as
// bootstrap.theme {current,options} (symmetric with appearance), so the page
// never has to guess; an unset or invalid ui.theme resolves to amber, and the
// exported colours for every palette are compared to the terminal definitions
// (theme.ExportPalettes), never to a copied hex table.

type bootstrapTheme struct {
	Theme struct {
		Current string   `json:"current"`
		Options []string `json:"options"`
	} `json:"theme"`
	Appearance struct {
		Current string   `json:"current"`
		Options []string `json:"options"`
	} `json:"appearance"`
	Themes []theme.PagePalette `json:"themes"`
}

// eFetchBootstrap reads the bootstrap from one exchange-authenticated server.
func eFetchBootstrap(t *testing.T, ss *settingsServer) bootstrapTheme {
	t.Helper()
	resp, raw := ss.do(t, "GET", "/api/bootstrap", "")
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/bootstrap: %d %s", resp.StatusCode, raw)
	}
	return decode[bootstrapTheme](t, raw)
}

// TestThemeNamesMatchExportedPalettes pins the theme object's option list to
// the exported palette order: amber first, then the terminal definitions.
func TestThemeNamesMatchExportedPalettes(t *testing.T) {
	palettes := theme.ExportPalettes()
	want := make([]string, 0, len(palettes))
	for _, palette := range palettes {
		want = append(want, palette.Name)
	}
	if got := ThemeNames(); !reflect.DeepEqual(got, want) {
		t.Fatalf("ThemeNames %v, want %v", got, want)
	}
	if len(want) == 0 || want[0] != "amber" {
		t.Fatalf("theme order %v, want amber first", want)
	}
}

// TestResolveThemeNameFallsBackToAmber pins the fallback: an empty, unknown,
// mixed-case or whitespace value never reaches the page as an unexported name.
func TestResolveThemeNameFallsBackToAmber(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", "amber"},
		{"   ", "amber"},
		{"neon", "amber"},
		{"AMBER", "amber"},
		{" Jade ", "jade"},
		{"mono", "mono"},
		{"glacier", "glacier"},
	} {
		if got := ResolveThemeName(tc.in); got != tc.want {
			t.Fatalf("ResolveThemeName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestBootstrapThemeDefaultsToAmber covers an unwired server (no config
// service): the documented defaults, with the full exported palette list.
func TestBootstrapThemeDefaultsToAmber(t *testing.T) {
	srv, err := New(Options{
		Sessions: session.NewMemory(session.MemoryOptions{}), CWD: t.TempDir(),
		Profile: "default", History: "not-saved", Approval: "ask",
		Token: "exchange-token", Dist: distFS(),
		StartTurn: func(context.Context, TurnRequest, event.Sink, interaction.Interactor) turn.Result {
			return turn.Result{}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Shutdown)
	client, base := exchange(t, srv.Handler())
	ss := &settingsServer{srv: srv, base: base, client: client}
	boot := eFetchBootstrap(t, ss)
	if boot.Theme.Current != "amber" {
		t.Fatalf("unwired bootstrap theme current %q, want amber", boot.Theme.Current)
	}
	if boot.Appearance.Current != "auto" {
		t.Fatalf("unwired bootstrap appearance current %q, want auto", boot.Appearance.Current)
	}
	if !reflect.DeepEqual(boot.Theme.Options, ThemeNames()) {
		t.Fatalf("unwired theme options %v", boot.Theme.Options)
	}
}

// TestBootstrapThemeFollowsConfig pins the configured values: ui.theme and
// ui.appearance are exported as current, the theme options match the palette
// order, and the exported colours equal theme.ExportPalettes exactly.
func TestBootstrapThemeFollowsConfig(t *testing.T) {
	ss := newSettingsServer(t, "defaults:\n  ui:\n    theme: jade\n    appearance: dark\n")
	boot := eFetchBootstrap(t, ss)
	if boot.Theme.Current != "jade" {
		t.Fatalf("configured bootstrap theme current %q, want jade", boot.Theme.Current)
	}
	if boot.Appearance.Current != "dark" {
		t.Fatalf("configured bootstrap appearance current %q, want dark", boot.Appearance.Current)
	}
	if !reflect.DeepEqual(boot.Theme.Options, ThemeNames()) {
		t.Fatalf("configured theme options %v", boot.Theme.Options)
	}
	if !reflect.DeepEqual(boot.Themes, theme.ExportPalettes()) {
		t.Fatalf("bootstrap themes differ from the terminal palette export")
	}
	// The configured palette is the one the page will apply: its colours are the
	// terminal definitions' colours.
	var jade *theme.PagePalette
	for index := range boot.Themes {
		if boot.Themes[index].Name == boot.Theme.Current {
			jade = &boot.Themes[index]
		}
	}
	if jade == nil {
		t.Fatalf("the current theme %q is not in the exported palette list", boot.Theme.Current)
	}
	var want *theme.PagePalette
	for index := range theme.ExportPalettes() {
		palette := theme.ExportPalettes()[index]
		if palette.Name == "jade" {
			want = &palette
		}
	}
	if want == nil || !reflect.DeepEqual(jade.Colors, want.Colors) || !reflect.DeepEqual(jade.Light, want.Light) {
		t.Fatalf("jade palette colours differ from the terminal definitions")
	}
}

// TestBootstrapThemeUnsetConfigIsAmber covers a wired server whose config file
// does not set ui.theme: the default brand is exported, not an empty string.
func TestBootstrapThemeUnsetConfigIsAmber(t *testing.T) {
	ss := newSettingsServer(t, "")
	boot := eFetchBootstrap(t, ss)
	if boot.Theme.Current != "amber" {
		t.Fatalf("unset config bootstrap theme current %q, want amber", boot.Theme.Current)
	}
}

// TestBootstrapThemeInvalidConfigFallsBackToAmber covers the defensive path: a
// config file that cannot be loaded (for example an unknown ui.theme written by
// hand after startup) keeps the documented amber default instead of leaving the
// page without a palette.
func TestBootstrapThemeInvalidConfigFallsBackToAmber(t *testing.T) {
	ss := newSettingsServer(t, "defaults:\n  ui:\n    theme: amber\n")
	if err := os.WriteFile(ss.path, []byte("defaults:\n  ui:\n    theme: neon\n"), 0600); err != nil {
		t.Fatal(err)
	}
	boot := eFetchBootstrap(t, ss)
	if boot.Theme.Current != "amber" {
		t.Fatalf("invalid config bootstrap theme current %q, want amber", boot.Theme.Current)
	}
	if boot.Appearance.Current != "auto" {
		t.Fatalf("invalid config bootstrap appearance current %q, want auto", boot.Appearance.Current)
	}
}
