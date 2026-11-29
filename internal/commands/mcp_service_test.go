package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
)

func TestMCPWriteUsesTheConfigService(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("defaults:\n  mcp:\n    servers: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := configsvc.New(configsvc.Options{Path: path})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	env := &Env{ConfigPath: filepath.Join(dir, "stale.yaml"), ConfigSvc: svc}
	if err := writeMCPServer(env, "demo", config.MCPServer{Transport: "stdio", Command: "echo"}, false); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "demo") {
		t.Fatalf("service file not written:\n%s", b)
	}
}
