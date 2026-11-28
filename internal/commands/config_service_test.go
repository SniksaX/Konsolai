package commands

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/result"
)

// TestConfigReadPathsMatchTheLegacyHelpers proves the service-backed /config
// forms produce the same bytes as the ConfigPath fallback, and that a set
// service wins over a stale ConfigPath.
func TestConfigReadPathsMatchTheLegacyHelpers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("defaults:\n  ui:\n    theme: jade\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := configsvc.New(configsvc.Options{Path: path})
	snap, err := svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	legacy := &Env{ConfigPath: path, Profile: snap}
	service := &Env{ConfigPath: filepath.Join(dir, "stale.yaml"), Profile: snap, ConfigSvc: svc}
	for _, sub := range [][]string{{"path"}, {"show"}, {"validate"}, {"diff"}} {
		t.Run(sub[0], func(t *testing.T) {
			oldRes, err := configData(context.Background(), legacy, sub)
			if err != nil {
				t.Fatal(err)
			}
			newRes, err := configData(context.Background(), service, sub)
			if err != nil {
				t.Fatal(err)
			}
			oldRaw, err := result.Marshal(oldRes)
			if err != nil {
				t.Fatal(err)
			}
			newRaw, err := result.Marshal(newRes)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(oldRaw, newRaw) {
				t.Fatalf("%s changed\n old: %s\n new: %s", sub[0], oldRaw, newRaw)
			}
			if oldRes.ExitCode != newRes.ExitCode {
				t.Fatalf("%s exit %d vs %d", sub[0], oldRes.ExitCode, newRes.ExitCode)
			}
		})
	}
}
