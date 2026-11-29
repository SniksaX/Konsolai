package tools

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/safety"
)

func TestPlanClassifierUsesTheConfigServiceExtras(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "config.yaml")
	if err := os.WriteFile(cfg, []byte("defaults:\n  safety:\n    extra_sensitive_paths: ['deploy/*.txt']\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := configsvc.New(configsvc.Options{Path: cfg})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(g, io.Discard, nil, nil, nil, Options{Config: svc, ExtraSensitive: []string{"ignored/*"}})
	plan, _ := reg.Get("propose_plan")
	act, err := plan.Prepare(`{"summary":"deploy","steps":["write deploy"],"files":["deploy/run.txt"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(act.Preview(), "runs code later: asks separately") {
		t.Fatalf("service extra not used: %q", act.Preview())
	}
}
