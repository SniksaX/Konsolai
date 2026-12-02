package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// writeTestConfig writes a config body into a temp dir and returns its path.
func writeTestConfig(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestSetFileValuePreservesComments writes a list through the typed writer and
// checks that the rest of the document, including comments and key order, is
// untouched.
func TestSetFileValuePreservesComments(t *testing.T) {
	path := writeTestConfig(t, `# top comment
default_profile: default
defaults:
  # keep this comment
  ui:
    theme: amber   # inline theme comment
  language:
    languages:
      - en
      - fr
  agent:
    approve: ask
`)
	if err := SetFileValue(path, "language.languages", []string{"en", "fr", "de"}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, want := range []string{"# top comment", "# keep this comment", "# inline theme comment", "theme: amber"} {
		if !strings.Contains(body, want) {
			t.Errorf("comment %q not preserved:\n%s", want, body)
		}
	}
	if !strings.Contains(body, "- de") {
		t.Errorf("list value not written:\n%s", body)
	}
	file, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := file.Resolve("")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := cfg.Language.Languages, []string{"en", "fr", "de"}; !reflect.DeepEqual(got, want) {
		t.Errorf("languages %v, want %v", got, want)
	}
}

// TestSetFileValueMirrorsProfileOverlays updates the same key in a profile
// overlay that already sets it, like SetFileKey does.
func TestSetFileValueMirrorsProfileOverlays(t *testing.T) {
	path := writeTestConfig(t, `defaults:
  language:
    languages:
      - en
profiles:
  work:
    language:
      languages:
        - fr
`)
	if err := SetFileValue(path, "language.languages", []string{"en", "de"}); err != nil {
		t.Fatal(err)
	}
	file, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	work, err := file.Resolve("work")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := work.Language.Languages, []string{"en", "de"}; !reflect.DeepEqual(got, want) {
		t.Errorf("profile languages %v, want %v", got, want)
	}
}

// TestSetFileValueScalars covers the scalar conversions and a rejected type.
func TestSetFileValueScalars(t *testing.T) {
	path := writeTestConfig(t, "defaults:\n  ui:\n    theme: amber\n")
	if err := SetFileValue(path, "agent.approve", "all_safe"); err != nil {
		t.Fatal(err)
	}
	if err := SetFileValue(path, "ui.code_highlight", false); err != nil {
		t.Fatal(err)
	}
	if err := SetFileValue(path, "ui.display_lines", 42); err != nil {
		t.Fatal(err)
	}
	if err := SetFileValue(path, "llm.temperature.answer", 0.5); err != nil {
		t.Fatal(err)
	}
	file, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := file.Resolve("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Agent.Approve != "all_safe" || cfg.UI.CodeHighlight || cfg.UI.DisplayLines != 42 || cfg.LLM.Temperature.Answer != 0.5 {
		t.Fatalf("unexpected config: approve=%q highlight=%v lines=%d temp=%g",
			cfg.Agent.Approve, cfg.UI.CodeHighlight, cfg.UI.DisplayLines, cfg.LLM.Temperature.Answer)
	}
	if err := SetFileValue(path, "ui.display_lines", map[string]any{"x": 1}); err == nil {
		t.Fatal("unsupported type accepted")
	}
}
