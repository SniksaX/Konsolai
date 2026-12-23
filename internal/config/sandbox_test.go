package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSandboxSetting: a typo in the file must not load as "auto" or "off".
func TestSandboxSetting(t *testing.T) {
	load := func(value string) (Profile, error) {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte("defaults:\n  safety:\n    sandbox: "+value+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := Load(path)
		if err != nil {
			return Profile{}, err
		}
		return f.Resolve("default")
	}
	for value, off := range map[string]bool{`"off"`: true, `"OFF"`: true, `" off "`: true, `auto`: false, `Auto`: false, `""`: false} {
		p, err := load(value)
		if err != nil || p.SandboxOff() != off {
			t.Errorf("%s: off %v, %v", value, p.SandboxOff(), err)
		}
	}
	for _, value := range []string{"of", "none", "no-sandbox"} {
		if _, err := load(value); err == nil || !strings.Contains(err.Error(), "safety.sandbox") {
			t.Errorf("%s: %v", value, err)
		}
	}
	if Builtin().SandboxOff() || (Config{}).SandboxOff() {
		t.Error("the sandbox is off without a setting")
	}
	p := Builtin()
	k, _ := KeyByPath("safety.sandbox")
	if err := k.SetString(&p, "of"); err == nil {
		t.Error("/set accepts of")
	}
}

// TestFileValueSurvivesTheFile: /set and the settings page write words that
// YAML text output puts in quotes, such as off.
func TestFileValueSurvivesTheFile(t *testing.T) {
	for _, k := range Keys() {
		if k.Kind != KindEnum || len(k.Allowed) == 0 {
			continue
		}
		for _, v := range k.Allowed {
			path := filepath.Join(t.TempDir(), "config.yaml")
			want := Builtin()
			if err := k.SetString(&want, v); err != nil {
				t.Fatal(err)
			}
			if err := SetFileKey(path, k.Path, k.FileValue(want), false); err != nil {
				t.Fatal(err)
			}
			f, err := Load(path)
			if err != nil {
				t.Fatalf("%s %s: %v", k.Path, v, err)
			}
			if got, err := f.Resolve("default"); err != nil || k.GetStr(got) != v {
				t.Errorf("%s: wrote %q, read %q %v", k.Path, v, k.GetStr(got), err)
			}
		}
	}
}
