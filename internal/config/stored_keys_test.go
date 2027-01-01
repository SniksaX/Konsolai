package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoredKeys(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	c := Builtin()
	c.Models = map[string]Model{"far": {APIKeyEnv: "FAR_ACCESS"}}
	t.Setenv("FAR_ACCESS", "value-of-far")
	t.Setenv("SHOP_API_KEY", "value-of-shop")
	t.Setenv("SHOP_COLOR", "value-of-color")
	has := func(value, name string) {
		t.Helper()
		keys, ok := c.StoredKeys()
		found := ""
		for _, k := range keys {
			if k.Value == value {
				found = k.Name
			}
		}
		if found != name || !ok {
			t.Errorf("%s: %q, ok %v", value, found, ok)
		}
	}
	has("value-of-far", "the variable FAR_ACCESS")
	has("value-of-shop", "the variable SHOP_API_KEY")
	has("value-of-color", "")
	t.Setenv("PWD", "/work/shop")
	t.Setenv("OLDPWD", "/work/other")
	t.Setenv("SSH_AUTH_SOCK", "/run/user/1000/agent.sock")
	t.Setenv("DB_PWD", "/work/db")
	has("/work/shop", "")
	has("/work/other", "")
	has("/run/user/1000/agent.sock", "")
	has("/work/db", "the variable DB_PWD")
	if err := WriteSecret("far", "value=in=file"); err != nil {
		t.Fatal(err)
	}
	has("value=in=file", "the stored key of far")

	file := filepath.Join(home, ".config", "konsolai", "secrets")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.StoredKeys(); ok {
		t.Error("a file that nobody can read counts as read")
	}
}
