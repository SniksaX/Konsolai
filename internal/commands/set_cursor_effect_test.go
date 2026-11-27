package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// TestCursorColorEffectIsFrontendOnly proves the ui.cursor_color ANSI bytes are
// produced by the terminal executor, never by the /set data function.
func TestCursorColorEffectIsFrontendOnly(t *testing.T) {
	old := theme.CursorColorOn()
	t.Cleanup(func() { theme.SetCursorColor(old) })
	restore := ui.ForceTheme(ui.Palette{Enabled: true, Truecolor: true, Scheme: "glacier"})
	t.Cleanup(restore)
	theme.SetCursorColor(true)

	env, out, errb := testEnv(t)
	env.Profile = config.Builtin()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("profiles:\n  default: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env.ConfigPath = path

	res, err := commitKeyResult(env, mustKey("ui.cursor_color"), "on", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 || errb.Len() != 0 {
		t.Fatalf("the data function wrote terminal bytes: out=%q err=%q", out.String(), errb.String())
	}
	if len(res.SideEffects) != 1 || res.SideEffects[0].Kind != result.SideEffectCursorColor || res.SideEffects[0].Detail != "on" {
		t.Fatalf("side effects %+v", res.SideEffects)
	}

	// The terminal adapter executes the effect and keeps the historical order:
	// the cursor bytes come before the feedback line.
	wantCursor := theme.OSC12(theme.RoleRGB(theme.Heading))
	if code := renderCommandResult(env, res, nil); code != 0 {
		t.Fatalf("exit %d", code)
	}
	want := wantCursor + "applied now\n"
	if out.String() != want {
		t.Fatalf("rendered %q want %q", out.String(), want)
	}

	// A plain data result with no cursor effect writes no cursor bytes.
	out.Reset()
	plain := result.Result{Items: []result.Item{result.Text{Text: "applied now\n"}}}
	if code := renderCommandResult(env, plain, nil); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if strings.Contains(out.String(), wantCursor) {
		t.Fatalf("a data result without the effect wrote the cursor: %q", out.String())
	}
}
