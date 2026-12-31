package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecretsFileModesAndLookup(t *testing.T) {
	keyAlpha := "sk" + "-alpha-secret"
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KONSOLAI_TEST_KEY", "")

	if err := WriteSecret("alpha", keyAlpha); err != nil {
		t.Fatal(err)
	}
	path, err := SecretPath()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, ".config", "konsolai", "secrets")
	if path != want {
		t.Fatalf("path %q want %q", path, want)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v err %v", fi.Mode().Perm(), err)
	}
	if fi, err := os.Stat(filepath.Dir(path)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v err %v", fi.Mode().Perm(), err)
	}
	if key, ok := ReadSecret("alpha"); !ok || key != keyAlpha {
		t.Fatalf("read %q %v", key, ok)
	}

	c := Config{Models: map[string]Model{"alpha": {APIKeyEnv: "KONSOLAI_TEST_KEY"}}}
	if key, err := c.ModelAPIKey("alpha"); err != nil || key != keyAlpha {
		t.Fatalf("fallback key %q err %v", key, err)
	}

	t.Setenv("KONSOLAI_TEST_KEY", "sk"+"-from-env")
	if key, err := c.ModelAPIKey("alpha"); err != nil || key != "sk"+"-from-env" {
		t.Fatalf("env key %q err %v", key, err)
	}

	// The env var is read at call time, not captured at construction.
	resolver := c.APIKeyResolver("alpha")
	t.Setenv("KONSOLAI_TEST_KEY", "sk"+"-rotated")
	if key, err := resolver(); err != nil || key != "sk"+"-rotated" {
		t.Fatalf("rotated key %q err %v", key, err)
	}
}

func TestMissingKeyNamesTheEnvironmentVariable(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("KONSOLAI_TEST_KEY", "")
	c := Config{Models: map[string]Model{"alpha": {APIKeyEnv: "KONSOLAI_TEST_KEY"}}}
	key, err := c.ModelAPIKey("alpha")
	if err == nil || key != "" {
		t.Fatalf("want missing-key error, got %q %v", key, err)
	}
	if !strings.Contains(err.Error(), "KONSOLAI_TEST_KEY") || !strings.Contains(err.Error(), "/set key alpha") {
		t.Fatalf("error does not name the env var or the fix: %v", err)
	}
	if strings.Contains(err.Error(), "sk-") {
		t.Fatalf("error leaks a key: %v", err)
	}
}

func TestSecretValueNeverRendered(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("KONSOLAI_TEST_KEY", "sk"+"-never-render-me")
	c := Builtin()
	m := c.Models["default"]
	m.APIKeyEnv = "KONSOLAI_TEST_KEY"
	c.Models["default"] = m
	out := renderShow(c)
	if strings.Contains(out, "sk"+"-never-render-me") {
		t.Fatal("config show rendered the key")
	}
	if !strings.Contains(out, "KONSOLAI_TEST_KEY") {
		t.Fatal("config show should name the environment variable")
	}
}

// useTempConfig points the default config file and the secrets file at a temporary home.
func useTempConfig(t *testing.T, body string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	for _, name := range []string{"KONSOLAI_ENDPOINT", "KONSOLAI_MODEL", "KONSOLAI_FAST_ENDPOINT", "KONSOLAI_FAST_MODEL"} {
		t.Setenv(name, "")
	}
	path := DefaultPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const twoProfiles = `defaults:
  roles:
    main: alpha
  models:
    alpha: {endpoint: "http://127.0.0.1:9/v1"}
    both: {endpoint: "http://127.0.0.1:9/v1"}
profiles:
  work:
    models:
      both: {endpoint: "http://127.0.0.1:9/v1"}
      desk: {endpoint: "http://127.0.0.1:9/v1"}
`

func storeKeys(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := WriteSecret(name, "value-of-"+name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUnusedSecretsLooksAtEveryProfile(t *testing.T) {
	path := useTempConfig(t, twoProfiles)
	storeKeys(t, "alpha", "both", "desk", "old", "gone", SearchKeyName)
	got, err := UnusedSecrets(path)
	if err != nil || strings.Join(got, " ") != "gone old" {
		t.Fatalf("unused %q, %v", got, err)
	}

	// Another config file uses the same secrets file, so both count.
	other := filepath.Join(t.TempDir(), "other.yaml")
	if err := os.WriteFile(other, []byte("defaults:\n  roles: {main: old}\n  models:\n    old: {endpoint: \"http://127.0.0.1:9/v1\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := UnusedSecrets(other); err != nil || strings.Join(got, " ") != "gone" {
		t.Fatalf("unused with another file %q, %v", got, err)
	}

	// A config that cannot be read must not make every key look unused.
	if err := os.WriteFile(path, []byte("defaults: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := UnusedSecrets(path); err == nil || len(got) != 0 {
		t.Fatalf("broken config: %q, %v", got, err)
	}
}

func TestModelStaysInAProfile(t *testing.T) {
	path := useTempConfig(t, twoProfiles)
	for name, want := range map[string]bool{"alpha": false, "both": true, "desk": true} {
		if got, err := ModelStays(path, "", name); err != nil || got != want {
			t.Errorf("%s stays: %v, %v", name, got, err)
		}
	}
}

func TestDeleteSecretKeepsTheOthers(t *testing.T) {
	useTempConfig(t, twoProfiles)
	storeKeys(t, "alpha", "old")
	path, _ := SecretPath()
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, err := DeleteSecret("old"); !ok || err != nil {
		t.Fatalf("delete: %v, %v", ok, err)
	}
	if _, ok := ReadSecret("old"); ok {
		t.Fatal("the key is still there")
	}
	if key, ok := ReadSecret("alpha"); !ok || key != "value-of-alpha" {
		t.Fatal("another key changed")
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, %v", fi.Mode(), err)
	}
	if ok, err := DeleteSecret("old"); ok || err != nil {
		t.Fatalf("second delete: %v, %v", ok, err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".secrets-*")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

// TestSecretsThatCannotBeReadStay: a write must not replace keys it could not read.
func TestSecretsThatCannotBeReadStay(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	useTempConfig(t, twoProfiles)
	storeKeys(t, "alpha")
	path, _ := SecretPath()
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if err := WriteSecret("both", "x"); err == nil {
		t.Fatal("the write went on without the old keys")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := ReadSecret("alpha"); !ok {
		t.Fatal("the old key is gone")
	}
}

// A model of the chosen profile is changed and removed there. Before, only the defaults
// changed, and the model came back after each delete.
func TestModelOfTheProfileIsRemoved(t *testing.T) {
	path := useTempConfig(t, twoProfiles)
	models := func(profile string) map[string]Model {
		t.Helper()
		f, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		c, err := f.Resolve(profile)
		if err != nil {
			t.Fatal(err)
		}
		return c.Models
	}
	m := models("work")["desk"]
	m.PriceIn = 3
	if err := UpsertProfileModel(path, "work", "desk", m, false); err != nil {
		t.Fatal(err)
	}
	if got := models("work")["desk"].PriceIn; got != 3 {
		t.Errorf("the price is %v", got)
	}
	if _, there := models("")["desk"]; there {
		t.Error("the model is in the defaults now")
	}
	for _, name := range []string{"desk", "both"} {
		if stays, err := ModelStays(path, "work", name); err != nil || stays {
			t.Errorf("%s stays: %v, %v", name, stays, err)
		}
		if err := UpsertProfileModel(path, "work", name, Model{}, true); err != nil {
			t.Fatal(err)
		}
		if _, there := models("work")[name]; there {
			t.Errorf("%s is still there", name)
		}
	}
}
