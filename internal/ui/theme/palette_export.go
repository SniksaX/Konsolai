package theme

import "strings"

// PagePalette is one terminal palette exported as structured color data for a
// non-terminal frontend. The chromatic roles come from the palette definitions
// in this package; the page-only roles the terminal does not model
// (background, panel, border, foreground) are blended from those roles, so no
// palette hex value is repeated here.
type PagePalette struct {
	Name   string            `json:"name"`
	Label  string            `json:"label"`
	Colors map[string]string `json:"colors"`
	Light  map[string]string `json:"light"`
}

// Page color keys shared by the dark and light maps.
const (
	PageBackground   = "background"
	PagePanel        = "panel"
	PageBorder       = "border"
	PageForeground   = "foreground"
	PageMuted        = "muted"
	PageSubtle       = "subtle"
	PageAccent       = "accent"
	PageAccentDim    = "accent_dim"
	PageHeading      = "heading"
	PageMeta         = "meta"
	PageBannerTop    = "banner_top"
	PageBannerBottom = "banner_bottom"
	PageSuccess      = "success"
	PageWarning      = "warning"
	PageDanger       = "danger"
	PageLink         = "link"
)

// pageKeys is the fixed key set of both exported maps, in display order.
var pageKeys = []string{
	PageBackground, PagePanel, PageBorder, PageForeground,
	PageMuted, PageSubtle, PageAccent, PageAccentDim, PageHeading, PageMeta,
	PageBannerTop, PageBannerBottom, PageSuccess, PageWarning, PageDanger, PageLink,
}

// ExportPalettes returns every terminal palette as page color data, in
// palette order (amber first).
func ExportPalettes() []PagePalette {
	out := make([]PagePalette, 0, len(PaletteNames))
	for _, name := range PaletteNames {
		roles := paletteRoles(name)
		hue := themes[NormalizePalette(name)]
		out = append(out, PagePalette{
			Name:   name,
			Label:  paletteLabel(name),
			Colors: pageColors(roles, hue, Dark),
			Light:  pageColors(roles, hue, Light),
		})
	}
	return out
}

// pageColors maps one appearance of a palette onto the page roles.
func pageColors(roles map[Role]roleRGB, hue hueRoles, appear Appearance) map[string]string {
	pick := func(r Role) RGB {
		pair := roles[r]
		if appear == Light {
			return pair.Light
		}
		return pair.Dark
	}
	var bgAnchor, fgAnchor RGB
	if appear == Light {
		bgAnchor = pick(Accent)
		fgAnchor = hue.Heading.Light
	} else {
		bgAnchor = pick(Accent)
		fgAnchor = hue.Heading.Dark
	}
	var background, panel, border, foreground RGB
	if appear == Light {
		background = mix(white, bgAnchor, 0.07)
		panel = mix(white, bgAnchor, 0.13)
		border = mix(white, bgAnchor, 0.30)
		foreground = mix(black, fgAnchor, 0.22)
	} else {
		background = mix(black, bgAnchor, 0.10)
		panel = mix(black, bgAnchor, 0.17)
		border = mix(black, bgAnchor, 0.32)
		foreground = mix(white, fgAnchor, 0.16)
	}
	return map[string]string{
		PageBackground:   background.Hex(),
		PagePanel:        panel.Hex(),
		PageBorder:       border.Hex(),
		PageForeground:   foreground.Hex(),
		PageMuted:        pick(Muted).Hex(),
		PageSubtle:       pick(Subtle).Hex(),
		PageAccent:       pick(Accent).Hex(),
		PageAccentDim:    pick(AccentDim).Hex(),
		PageHeading:      pick(Heading).Hex(),
		PageMeta:         pick(Meta).Hex(),
		PageBannerTop:    pairFor(hue.BannerTop, appear).Hex(),
		PageBannerBottom: pairFor(hue.BannerBottom, appear).Hex(),
		PageSuccess:      pairFor(sharedRoles[Success], appear).Hex(),
		PageWarning:      pairFor(sharedRoles[Warn], appear).Hex(),
		PageDanger:       pairFor(sharedRoles[Error], appear).Hex(),
		PageLink:         pairFor(sharedRoles[Link], appear).Hex(),
	}
}

func pairFor(p roleRGB, appear Appearance) RGB {
	if appear == Light {
		return p.Light
	}
	return p.Dark
}

var (
	white = RGB{R: 255, G: 255, B: 255}
	black = RGB{}
)

// mix blends a toward b by t (0 keeps a, 1 yields b).
func mix(a, b RGB, t float64) RGB {
	lerp := func(x, y uint8) uint8 {
		return uint8(float64(x) + (float64(y)-float64(x))*t + 0.5)
	}
	return RGB{lerp(a.R, b.R), lerp(a.G, b.G), lerp(a.B, b.B)}
}

// paletteLabel returns the display label for a palette name.
func paletteLabel(name string) string {
	if name == "" {
		return ""
	}
	return strings.ToUpper(name[:1]) + name[1:]
}
