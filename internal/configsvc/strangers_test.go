package configsvc

import (
	"os"
	"path/filepath"
	"testing"
)

// A copy of the settings keeps the answer about the servers.
func TestStrangersInACopy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	text := "default_profile: home\nprofiles:\n  home:\n    mcp:\n      servers:\n        a: {transport: stdio, command: x, strangers: false}\n        b: {transport: stdio, command: x}\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := New(Options{Path: path})
	loaded, err := svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, cfg := range []struct{ a, b bool }{{loaded.MCP.Servers["a"].Strangers(), loaded.MCP.Servers["b"].Strangers()}, {svc.Snapshot().MCP.Servers["a"].Strangers(), svc.Snapshot().MCP.Servers["b"].Strangers()}} {
		if cfg.a || !cfg.b {
			t.Errorf("%+v", cfg)
		}
	}
}
