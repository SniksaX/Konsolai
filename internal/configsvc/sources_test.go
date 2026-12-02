package configsvc

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeServiceConfig(t *testing.T, profile, body string) (string, *Service) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path, New(Options{Path: path, Profile: profile})
}

// TestSourcesReportsTheResolverOrder pins the source of keys that come from the
// file defaults, a profile overlay, the environment and the built-in defaults.
func TestSourcesReportsTheResolverOrder(t *testing.T) {
	t.Setenv("KONSOLAI_BUILD_THINKING", "until_plan")
	_, svc := writeServiceConfig(t, "work", `default_profile: work
defaults:
  agent:
    approve: all_safe
  ui:
    theme: jade
profiles:
  work:
    ui:
      theme: mono
`)
	sources, err := svc.Sources()
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"ui.theme":             "profile",
		"agent.approve":        "file",
		"agent.build_thinking": "environment",
		"ui.appearance":        "default",
	}
	for key, want := range cases {
		if got := sources[key]; got != want {
			t.Errorf("%s source %q, want %q", key, got, want)
		}
	}
}

// TestSourcesMissingFileIsAllDefault covers a first run with no config file.
func TestSourcesMissingFileIsAllDefault(t *testing.T) {
	svc := New(Options{Path: filepath.Join(t.TempDir(), "absent.yaml")})
	sources, err := svc.Sources()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range sourceKeys() {
		if got := sources[k]; got != "default" {
			t.Errorf("%s source %q, want default", k, got)
		}
	}
}

// sourceKeys returns a few keys that no environment variable overrides in the
// test process.
func sourceKeys() []string {
	return []string{"ui.theme", "agent.approve", "ui.appearance"}
}

// TestProfilesListsAndSelects profiles from the file and the environment.
func TestProfilesListsAndSelects(t *testing.T) {
	path, _ := writeServiceConfig(t, "", `default_profile: alpha
profiles:
  alpha: {}
  beta: {}
`)
	svc := New(Options{Path: path})
	current, all, err := svc.Profiles()
	if err != nil {
		t.Fatal(err)
	}
	if current != "alpha" {
		t.Fatalf("current %q, want alpha", current)
	}
	if want := []string{"default", "alpha", "beta"}; !reflect.DeepEqual(all, want) {
		t.Fatalf("profiles %v, want %v", all, want)
	}
	t.Setenv("KONSOLAI_PROFILE", "beta")
	current, _, err = svc.Profiles()
	if err != nil {
		t.Fatal(err)
	}
	if current != "beta" {
		t.Fatalf("current %q, want beta from KONSOLAI_PROFILE", current)
	}
}

// TestSetDefaultProfileWritesAndRefuses covers the conservative profile switch.
func TestSetDefaultProfileWritesAndRefuses(t *testing.T) {
	path, svc := writeServiceConfig(t, "", "# keep me\nprofiles:\n  work:\n    ui:\n      theme: jade\n  other: {}\ndefault_profile: work\n")
	if err := svc.SetDefaultProfile("missing"); !errors.Is(err, ErrUnknownProfile) {
		t.Fatalf("unknown profile error %v", err)
	}
	t.Setenv("KONSOLAI_PROFILE", "work")
	if err := svc.SetDefaultProfile("other"); !errors.Is(err, ErrProfileFixedByEnvironment) {
		t.Fatalf("environment profile error %v", err)
	}
	t.Setenv("KONSOLAI_PROFILE", "")
	if err := svc.SetDefaultProfile("other"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "# keep me") || !strings.Contains(string(raw), "default_profile: other") {
		t.Fatalf("file after switch:\n%s", raw)
	}
}

// TestApplyValuePersistsLists applies a list through the typed writer and checks
// the snapshot and the file comment preservation.
func TestApplyValuePersistsLists(t *testing.T) {
	path, svc := writeServiceConfig(t, "", `# header
defaults:
  ui:
    theme: amber   # inline
`)
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	effect, cfg, err := svc.ApplyValue("language.languages", []string{"en", "fr", "de"})
	if err != nil {
		t.Fatal(err)
	}
	if effect != ApplyNextTurn {
		t.Errorf("effect %v, want next turn", effect)
	}
	if want := []string{"en", "fr", "de"}; !reflect.DeepEqual(cfg.Language.Languages, want) {
		t.Fatalf("snapshot languages %v, want %v", cfg.Language.Languages, want)
	}
	if got := svc.Snapshot().Language.Languages; !reflect.DeepEqual(got, cfg.Language.Languages) {
		t.Fatalf("snapshot not refreshed: %v", got)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "# header") || !strings.Contains(string(raw), "# inline") {
		t.Fatalf("comments lost:\n%s", raw)
	}
	if _, _, err := svc.ApplyValue("nope.key", true); err == nil {
		t.Fatal("unknown key accepted")
	}
}

// TestApplyValueRejectsInvalidListValue restores the file when validation fails.
func TestApplyValueRejectsInvalidListValue(t *testing.T) {
	path, svc := writeServiceConfig(t, "", "defaults:\n  ui:\n    theme: amber\n")
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.ApplyValue("ui.ctx_warn_pct", []string{"not", "a", "number"}); err == nil {
		t.Fatal("invalid value accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("file not restored:\nbefore:%s\nafter:%s", before, after)
	}
}
