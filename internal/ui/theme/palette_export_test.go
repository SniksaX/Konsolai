package theme

import "testing"

// TestExportPalettesMatchDefinitions pins the exported page palettes to the
// terminal palette definitions: every palette in order, every page key, and the
// chromatic roles equal to what the terminal paints. The tests never hardcode a
// palette hex value.
func TestExportPalettesMatchDefinitions(t *testing.T) {
	got := ExportPalettes()
	if len(got) != len(PaletteNames) {
		t.Fatalf("%d palettes, want %d", len(got), len(PaletteNames))
	}
	if got[0].Name != "amber" {
		t.Fatalf("first palette %q, want amber", got[0].Name)
	}
	seen := map[string]bool{}
	for i, p := range got {
		if p.Name != PaletteNames[i] {
			t.Errorf("palette %d is %q, want %q", i, p.Name, PaletteNames[i])
		}
		if seen[p.Name] {
			t.Errorf("duplicate palette %q", p.Name)
		}
		seen[p.Name] = true
		if p.Label == "" || p.Label == p.Name {
			t.Errorf("%s: label %q", p.Name, p.Label)
		}
		for _, keys := range []map[string]string{p.Colors, p.Light} {
			if len(keys) != len(pageKeys) {
				t.Errorf("%s: %d colors, want %d", p.Name, len(keys), len(pageKeys))
			}
			for _, k := range pageKeys {
				v, ok := keys[k]
				if !ok {
					t.Errorf("%s: missing color %q", p.Name, k)
					continue
				}
				if len(v) != 7 || v[0] != '#' {
					t.Errorf("%s: color %q is %q, want #RRGGBB", p.Name, k, v)
				}
			}
		}
		// Chromatic roles are the terminal definitions, per appearance.
		for role, key := range map[Role]string{
			Accent: PageAccent, AccentDim: PageAccentDim, Heading: PageHeading,
			Muted: PageMuted, Subtle: PageSubtle, Meta: PageMeta,
			Success: PageSuccess, Error: PageDanger, Warn: PageWarning, Link: PageLink,
			BannerTop: PageBannerTop, BannerBottom: PageBannerBottom,
		} {
			if want := roleColor(p.Name, Dark, role).Hex(); p.Colors[key] != want {
				t.Errorf("%s dark %s = %s, terminal is %s", p.Name, key, p.Colors[key], want)
			}
			if want := roleColor(p.Name, Light, role).Hex(); p.Light[key] != want {
				t.Errorf("%s light %s = %s, terminal is %s", p.Name, key, p.Light[key], want)
			}
		}
	}
}

// TestExportPalettesReadable keeps the derived background/foreground pairs
// legible for every palette and appearance.
func TestExportPalettesReadable(t *testing.T) {
	for _, p := range ExportPalettes() {
		for name, colors := range map[string]map[string]string{"dark": p.Colors, "light": p.Light} {
			fg, okFg := parseHex(colors[PageForeground])
			bg, okBg := parseHex(colors[PageBackground])
			if !okFg || !okBg {
				t.Fatalf("%s %s: bad hex pair %q/%q", p.Name, name, colors[PageForeground], colors[PageBackground])
			}
			if got := Contrast(fg, bg); got < 4.5 {
				t.Errorf("%s %s: foreground/background contrast %.2f < 4.5", p.Name, name, got)
			}
			if colors[PageForeground] == colors[PageBackground] {
				t.Errorf("%s %s: foreground equals background", p.Name, name)
			}
			if colors[PagePanel] == colors[PageBackground] || colors[PageBorder] == colors[PageBackground] {
				t.Errorf("%s %s: panel/border collapses into the background", p.Name, name)
			}
		}
	}
}

func parseHex(s string) (RGB, bool) {
	if len(s) != 7 || s[0] != '#' {
		return RGB{}, false
	}
	var v RGB
	for i, dst := range []*uint8{&v.R, &v.G, &v.B} {
		hi := hexVal(s[1+i*2])
		lo := hexVal(s[2+i*2])
		if hi < 0 || lo < 0 {
			return RGB{}, false
		}
		*dst = uint8(hi*16 + lo)
	}
	return v, true
}

func hexVal(b byte) int {
	switch {
	case b >= '0' && b <= '9':
		return int(b - '0')
	case b >= 'A' && b <= 'F':
		return int(b-'A') + 10
	case b >= 'a' && b <= 'f':
		return int(b-'a') + 10
	}
	return -1
}

// TestExportPaletteLightDiffers keeps the light map from being a copy of dark.
func TestExportPaletteLightDiffers(t *testing.T) {
	for _, p := range ExportPalettes() {
		same := 0
		for _, k := range pageKeys {
			if p.Colors[k] == p.Light[k] {
				same++
			}
		}
		if same == len(pageKeys) {
			t.Errorf("%s: light map is identical to dark", p.Name)
		}
	}
}
