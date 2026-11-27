package ui

import (
	"bytes"
	"testing"

	cmdresult "github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// ApplyResultEffects is the terminal executor for a data result's side effects:
// the command never writes these bytes itself.
func TestApplyResultEffectsCursorColor(t *testing.T) {
	old := theme.CursorColorOn()
	t.Cleanup(func() { theme.SetCursorColor(old) })
	restore := ForceTheme(Palette{Enabled: true, Truecolor: true, Scheme: "glacier"})
	t.Cleanup(restore)

	theme.SetCursorColor(true)
	var out bytes.Buffer
	ApplyResultEffects(&out, []cmdresult.SideEffect{{Kind: cmdresult.SideEffectCursorColor, Detail: "on"}})
	want := theme.OSC12(theme.RoleRGB(theme.Heading))
	if out.String() != want {
		t.Fatalf("cursor effect %q want %q", out.String(), want)
	}

	out.Reset()
	ApplyResultEffects(&out, []cmdresult.SideEffect{{Kind: "file_write", Path: "x"}})
	if out.Len() != 0 {
		t.Fatalf("a non-terminal effect wrote %q", out.String())
	}
	ApplyResultEffects(&out, []cmdresult.SideEffect{{Kind: cmdresult.SideEffectCursorColor, Detail: "off"}})
	if out.Len() != 0 {
		t.Fatalf("an off cursor effect wrote %q", out.String())
	}

	theme.SetCursorColor(false)
	ApplyResultEffects(&out, []cmdresult.SideEffect{{Kind: cmdresult.SideEffectCursorColor, Detail: "on"}})
	if out.Len() != 0 {
		t.Fatalf("a disabled cursor wrote %q", out.String())
	}
}

func TestApplyResultEffectsNilSafe(t *testing.T) {
	ApplyResultEffects(nil, []cmdresult.SideEffect{{Kind: cmdresult.SideEffectCursorColor, Detail: "on"}})
}
