package main

import (
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// TestEntrySharesOneConfigService pins the process wiring: the runner and the
// command environment (which the REPL also receives) carry the same instance.
func TestEntrySharesOneConfigService(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	svc := configsvc.New(configsvc.Options{Flag: path, Profile: "default"})
	if got := svc.Path(); got != path {
		t.Fatalf("path %q want %q", got, path)
	}
	runner := &turn.Runner{Config: svc}
	env := commandEnv(runner, nil, config.Builtin(), t.TempDir(), nil, invocation{}, nil, svc)
	if runner.Config != svc {
		t.Fatal("runner does not carry the process service")
	}
	if env.ConfigSvc != svc {
		t.Fatal("command environment does not carry the process service")
	}
	if env.ConfigPath != svc.Path() {
		t.Fatalf("env path %q service %q", env.ConfigPath, svc.Path())
	}
}
