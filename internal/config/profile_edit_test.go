package config

import (
	"os"
	"strings"
	"testing"
)

// TestSetDefaultProfilePreservesDocument writes the default profile and keeps
// the surrounding comments and profiles intact.
func TestSetDefaultProfilePreservesDocument(t *testing.T) {
	path := writeTestConfig(t, `# header comment
default_profile: alpha
profiles:
  # first profile
  alpha:
    ui:
      theme: jade
  beta:
    ui:
      theme: mono
defaults:
  ui:
    theme: amber   # keep
`)
	if err := SetDefaultProfile(path, "beta"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, want := range []string{"# header comment", "# first profile", "# keep", "theme: jade", "theme: mono"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q not preserved:\n%s", want, body)
		}
	}
	file, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if file.DefaultProfile != "beta" {
		t.Fatalf("default_profile %q, want beta", file.DefaultProfile)
	}
	cfg, err := file.Resolve("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Name != "beta" || cfg.UI.Theme != "mono" {
		t.Fatalf("resolved profile %q theme %q", cfg.Name, cfg.UI.Theme)
	}
}

// TestSetDefaultProfileCreatesFile writes a new file when none exists.
func TestSetDefaultProfileCreatesFile(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/config.yaml"
	if err := SetDefaultProfile(path, "work"); err != nil {
		t.Fatal(err)
	}
	file, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if file.DefaultProfile != "work" {
		t.Fatalf("default_profile %q, want work", file.DefaultProfile)
	}
}

// TestSetDefaultProfileRejectsBadName refuses empty and multi-line names.
func TestSetDefaultProfileRejectsBadName(t *testing.T) {
	path := writeTestConfig(t, "default_profile: default\n")
	for _, name := range []string{"", "bad name", "a\nb"} {
		if err := SetDefaultProfile(path, name); err == nil {
			t.Errorf("accepted profile name %q", name)
		}
	}
}
