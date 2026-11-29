package commands

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
)

func TestDoctorConfigCheckUsesTheServicePath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("defaults: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := configsvc.New(configsvc.Options{Path: path})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	env := &Env{ConfigPath: filepath.Join(dir, "stale.yaml"), Profile: config.Builtin(), ConfigSvc: svc}
	file, _ := checkConfigFile(env)
	if file.mark != "✓" || file.detail != path {
		t.Fatalf("doctor used the stale path: %+v", file)
	}
}
