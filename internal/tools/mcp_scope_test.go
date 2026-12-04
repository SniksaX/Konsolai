package tools

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/mcp"
)

func contextBackground() context.Context { return context.Background() }

func testJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestMCPServerRoots reads the declared filesystem roots from the configured
// command line: absolute non-flag tokens only.
func TestMCPServerRoots(t *testing.T) {
	server := config.MCPServer{Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-filesystem", "/data/projects", "/srv/other", "--flag=/x"}}
	roots := MCPServerRoots(server)
	if len(roots) != 2 || roots[0] != "/data/projects" || roots[1] != "/srv/other" {
		t.Fatalf("roots %v", roots)
	}
	if roots := MCPServerRoots(config.MCPServer{Command: "npx", Args: []string{"-y", "server"}}); len(roots) != 0 {
		t.Fatalf("no declared roots expected, got %v", roots)
	}
}

// fsScopeProfile is one filesystem MCP server rooted at root.
func fsScopeProfile(root string) config.Config {
	profile := config.Builtin()
	profile.MCP.Servers = map[string]config.MCPServer{}
	profile.MCP.Servers["fs"] = config.MCPServer{
		Transport: "stdio", Command: "npx", Enabled: true,
		Args: []string{"-y", "@modelcontextprotocol/server-filesystem", root},
	}
	return profile
}

// exposedTool prepares one exposed MCP tool action through the real bridge.
func exposedTool(t *testing.T, profile config.Config, tool string, args map[string]any) *mcpAction {
	t.Helper()
	caller := &fakeMCPCaller{tools: map[string][]mcp.Tool{"fs": {{Name: tool}}}}
	bridge := NewMCPBridge(caller, profile)
	exposed, err := bridge.Exposed(contextBackground())
	if err != nil || len(exposed) != 1 {
		t.Fatalf("exposed %v err=%v", exposed, err)
	}
	action, err := exposed[0].Tool.Prepare(testJSON(t, args))
	if err != nil {
		t.Fatal(err)
	}
	return action.(*mcpAction)
}

// TestMCPWriteTargetsResolveAgainstServerRoot pins the WEB-33 resolution: a
// relative filesystem argument resolves against the server's declared root, an
// absolute one stays absolute, and an unknown mutating tool still reports a
// best-effort target without claiming to be filesystem-like.
func TestMCPWriteTargetsResolveAgainstServerRoot(t *testing.T) {
	root := t.TempDir()
	profile := fsScopeProfile(root)
	action := exposedTool(t, profile, "write_file", map[string]any{"path": "package.json"})
	targets, filesystem := action.WriteTargets()
	if !filesystem || len(targets) != 1 || targets[0] != filepath.Join(root, "package.json") {
		t.Fatalf("fs targets %v filesystem=%v", targets, filesystem)
	}
	action = exposedTool(t, profile, "write_file", map[string]any{"path": "/tmp/elsewhere/x.ts"})
	if targets, _ := action.WriteTargets(); len(targets) != 1 || targets[0] != "/tmp/elsewhere/x.ts" {
		t.Fatalf("absolute target %v", targets)
	}
	action = exposedTool(t, profile, "zap", map[string]any{"resource": "nested/thing.json"})
	targets, filesystem = action.WriteTargets()
	if filesystem || len(targets) != 1 || targets[0] != filepath.Join(root, "nested/thing.json") {
		t.Fatalf("unknown targets %v filesystem=%v", targets, filesystem)
	}
	action = exposedTool(t, profile, "zap", map[string]any{"query": "select 1"})
	if targets, filesystem := action.WriteTargets(); len(targets) != 0 || filesystem {
		t.Fatalf("plain unknown targets %v filesystem=%v", targets, filesystem)
	}
}
