package web

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

type bootstrapResponse struct {
	App    string `json:"app"`
	Themes []struct {
		Name   string            `json:"name"`
		Label  string            `json:"label"`
		Colors map[string]string `json:"colors"`
		Light  map[string]string `json:"light"`
	} `json:"themes"`
	Appearance struct {
		Current string   `json:"current"`
		Options []string `json:"options"`
	} `json:"appearance"`
	ApprovalMode string `json:"approval_mode"`
}

// getBootstrap fetches and decodes the bootstrap payload.
func getBootstrap(t *testing.T, ss *settingsServer) bootstrapResponse {
	t.Helper()
	resp, raw := ss.do(t, http.MethodGet, "/api/bootstrap", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/bootstrap: %d %s", resp.StatusCode, raw)
	}
	return decode[bootstrapResponse](t, raw)
}

// TestBootstrapThemesMatchTheTerminalDefinitions checks the exported themes
// against the terminal palette source: names in order, labels, and the
// chromatic colors equal to what the terminal paints (no hex is hardcoded).
func TestBootstrapThemesMatchTheTerminalDefinitions(t *testing.T) {
	ss := newSettingsServer(t, "")
	body := getBootstrap(t, ss)
	if len(body.Themes) != len(theme.PaletteNames) {
		t.Fatalf("%d themes, want %d", len(body.Themes), len(theme.PaletteNames))
	}
	if body.Themes[0].Name != "amber" {
		t.Fatalf("first theme %q, want amber", body.Themes[0].Name)
	}
	for i, got := range body.Themes {
		if got.Name != theme.PaletteNames[i] {
			t.Errorf("theme %d is %q, want %q", i, got.Name, theme.PaletteNames[i])
		}
		if got.Label == "" || !strings.HasPrefix(got.Label, strings.ToUpper(got.Name[:1])) {
			t.Errorf("%s: label %q", got.Name, got.Label)
		}
		for _, keys := range []map[string]string{got.Colors, got.Light} {
			for _, want := range []string{"background", "panel", "border", "foreground", "accent", "muted", "success", "warning", "danger"} {
				if _, ok := keys[want]; !ok {
					t.Errorf("%s: missing %q color", got.Name, want)
				}
			}
		}
		restore := theme.Force(true, true, got.Name, theme.Dark)
		wantAccent := theme.RoleRGB(theme.Accent).Hex()
		wantHeading := theme.RoleRGB(theme.Heading).Hex()
		wantError := theme.RoleRGB(theme.Error).Hex()
		restore()
		if got.Colors["accent"] != wantAccent {
			t.Errorf("%s accent %s, terminal %s", got.Name, got.Colors["accent"], wantAccent)
		}
		if got.Colors["heading"] != wantHeading {
			t.Errorf("%s heading %s, terminal %s", got.Name, got.Colors["heading"], wantHeading)
		}
		if got.Colors["danger"] != wantError {
			t.Errorf("%s danger %s, terminal %s", got.Name, got.Colors["danger"], wantError)
		}
	}
}

// TestBootstrapAppearanceAndApproval checks the appearance current/options and
// the process approval default.
func TestBootstrapAppearanceAndApproval(t *testing.T) {
	ss := newSettingsServer(t, "defaults:\n  ui:\n    appearance: light\n")
	body := getBootstrap(t, ss)
	if body.Appearance.Current != "light" {
		t.Errorf("appearance current %q, want light", body.Appearance.Current)
	}
	if strings.Join(body.Appearance.Options, ",") != "auto,dark,light" {
		t.Errorf("appearance options %v", body.Appearance.Options)
	}
	if body.ApprovalMode != "ask" {
		t.Errorf("approval_mode %q, want ask", body.ApprovalMode)
	}
}

// TestBootstrapThemeWritesApplyThroughConfig writes ui.theme and ui.appearance
// through POST /api/config and checks the persistence and the next bootstrap.
func TestBootstrapThemeWritesApplyThroughConfig(t *testing.T) {
	ss := newSettingsServer(t, "# keep me\ndefaults:\n  ui:\n    theme: amber   # inline\n")
	resp, raw := ss.do(t, http.MethodPost, "/api/config", `{"key":"ui.theme","value":"jade"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("theme write: %d %s", resp.StatusCode, raw)
	}
	resp, raw = ss.do(t, http.MethodPost, "/api/config", `{"key":"ui.appearance","value":"dark"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("appearance write: %d %s", resp.StatusCode, raw)
	}
	body := getBootstrap(t, ss)
	if body.Appearance.Current != "dark" {
		t.Errorf("next bootstrap appearance %q, want dark", body.Appearance.Current)
	}
	file, err := os.ReadFile(ss.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# keep me", "# inline", "theme: jade", "appearance: dark"} {
		if !strings.Contains(string(file), want) {
			t.Errorf("config file missing %q:\n%s", want, file)
		}
	}
	_, raw = ss.do(t, http.MethodGet, "/api/config", "")
	if !strings.Contains(string(raw), `"jade"`) {
		t.Errorf("GET /api/config does not report the new theme: %s", raw)
	}
}

// TestBootstrapUnwiredIsHermetic checks an unwired server still serves the
// themes and never reads the developer's config file.
func TestBootstrapUnwiredIsHermetic(t *testing.T) {
	ResetConfigWiring()
	srv, _ := testServer(t)
	client, base := exchange(t, srv.Handler())
	resp, err := client.Get(base + "/api/bootstrap")
	if err != nil {
		t.Fatal(err)
	}
	raw := make([]byte, 0)
	buf := make([]byte, 4096)
	for {
		n, rerr := resp.Body.Read(buf)
		raw = append(raw, buf[:n]...)
		if rerr != nil {
			break
		}
	}
	resp.Body.Close()
	var body bootstrapResponse
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Themes) != len(theme.PaletteNames) {
		t.Fatalf("%d themes", len(body.Themes))
	}
	if body.Appearance.Current != "auto" {
		t.Fatalf("unwired appearance %q, want auto", body.Appearance.Current)
	}
	if body.ApprovalMode != "ask" {
		t.Fatalf("approval_mode %q", body.ApprovalMode)
	}
}
