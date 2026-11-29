package configsvc_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
)

func TestApplyMCPServerUsesTheServiceFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("defaults:\n  mcp:\n    servers: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := configsvc.New(configsvc.Options{Path: path})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	srv := config.MCPServer{Transport: "stdio", Command: "echo", Args: []string{"hi"}}
	if _, err := svc.ApplyMCPServer("demo", srv, false); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "demo") || !strings.Contains(string(b), "echo") {
		t.Fatalf("server missing:\n%s", b)
	}
	if _, err := svc.ApplyMCPServer("demo", config.MCPServer{}, true); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	if strings.Contains(string(b), "demo") {
		t.Fatalf("server not removed:\n%s", b)
	}
}
