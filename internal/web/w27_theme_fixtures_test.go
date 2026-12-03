package web

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// WEB-27 P3(d): the real-bootstrap theme fixture. The page's contrast guard
// (web/tests/theme_contrast.test.ts) derives every CSS variable from these
// palettes, so the fixture must come from the REAL bootstrap export instead of
// a hand-written table.
//
// Record with:
//
//	KONSOLAI_UPDATE_THEME_FIXTURES=1 go test ./internal/web -run W27ThemeFixture
//
// Without the flag the test verifies the committed fixture still matches the
// live bootstrap (themes, current theme and appearance options), so a palette
// change that forgets the fixture fails here.
const w27ThemeFixtureFlag = "KONSOLAI_UPDATE_THEME_FIXTURES"

// w27ThemeFixturePath is web/tests/fixtures/themes.json, resolved from this
// source file so the test works from any working directory.
func w27ThemeFixturePath(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve the test source path")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "web", "tests", "fixtures", "themes.json")
}

// w27LiveBootstrapTheme reads the real bootstrap of an unwired server: the
// documented defaults (amber current theme, auto appearance) with the full
// exported palette list.
func w27LiveBootstrapTheme(t *testing.T) bootstrapTheme {
	t.Helper()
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
	return eFetchBootstrap(t, ss)
}

func TestW27ThemeFixtureRecorder(t *testing.T) {
	if os.Getenv(w27ThemeFixtureFlag) != "1" {
		t.Skipf("set %s=1 to record %s from the live bootstrap", w27ThemeFixtureFlag, "web/tests/fixtures/themes.json")
	}
	live := w27LiveBootstrapTheme(t)
	raw, err := json.MarshalIndent(live, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	path := w27ThemeFixturePath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("recorded %d themes into %s", len(live.Themes), path)
}

func TestW27ThemeFixtureMatchesLiveBootstrap(t *testing.T) {
	if os.Getenv(w27ThemeFixtureFlag) == "1" {
		t.Skipf("%s=1 records the fixture; the verifier is skipped in that mode", w27ThemeFixtureFlag)
	}
	raw, err := os.ReadFile(w27ThemeFixturePath(t))
	if err != nil {
		t.Fatalf("read the theme fixture: %v (run KONSOLAI_UPDATE_THEME_FIXTURES=1 go test ./internal/web -run W27ThemeFixture)", err)
	}
	var committed bootstrapTheme
	if err := json.Unmarshal(raw, &committed); err != nil {
		t.Fatalf("decode the theme fixture: %v", err)
	}
	live := w27LiveBootstrapTheme(t)
	if !reflect.DeepEqual(committed.Themes, live.Themes) {
		t.Fatalf("web/tests/fixtures/themes.json is stale: themes differ from the live bootstrap; run KONSOLAI_UPDATE_THEME_FIXTURES=1 go test ./internal/web -run W27ThemeFixture")
	}
	if committed.Theme.Current != live.Theme.Current || !reflect.DeepEqual(committed.Theme.Options, live.Theme.Options) {
		t.Fatalf("web/tests/fixtures/themes.json is stale: theme %+v, live %+v", committed.Theme, live.Theme)
	}
	if committed.Appearance.Current != live.Appearance.Current || !reflect.DeepEqual(committed.Appearance.Options, live.Appearance.Options) {
		t.Fatalf("web/tests/fixtures/themes.json is stale: appearance %+v, live %+v", committed.Appearance, live.Appearance)
	}
	// The fixture is what the contrast guard trusts: amber must be first and
	// every palette must carry both appearance maps.
	if len(committed.Themes) == 0 || committed.Themes[0].Name != "amber" {
		t.Fatalf("the fixture does not start with amber: %+v", committed.Themes)
	}
	for _, palette := range committed.Themes {
		if len(palette.Colors) == 0 || len(palette.Light) == 0 {
			t.Fatalf("the fixture palette %q has no dark/light map", palette.Name)
		}
	}
}
