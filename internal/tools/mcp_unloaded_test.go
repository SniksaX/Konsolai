package tools

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/mcp"
)

// listFailCaller lists tools for the servers in tools and fails for the ones in
// down, like servers that could not be reached.
type listFailCaller struct {
	fakeMCPCaller
	down map[string]bool
}

func (c *listFailCaller) Tools(ctx context.Context, server string) ([]mcp.Tool, error) {
	if c.down[server] {
		return nil, errors.New("mcp: server " + server + ": connect: context deadline exceeded")
	}
	return c.fakeMCPCaller.Tools(ctx, server)
}

func unloadedBridge() *MCPBridge {
	caller := &listFailCaller{
		fakeMCPCaller: fakeMCPCaller{tools: map[string][]mcp.Tool{
			"fs": {mcpToolFake("read_text", "Read a text file.", false)},
		}},
		down: map[string]bool{"billy": true},
	}
	ask := mcpServer(config.MCPTrustAsk)
	return NewMCPBridge(caller, mcpProfile(map[string]config.MCPServer{"billy": ask, "fs": ask}))
}

// TestFindToolSaysTheCatalogIsNotLoadedYet: a server whose tools could not be
// listed is reported as "catalog not loaded yet" and named, never as "no MCP
// tool matched" (the server may well have the tool).
func TestFindToolSaysTheCatalogIsNotLoadedYet(t *testing.T) {
	tool, err := unloadedBridge().FindTool(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	act, _ := tool.Prepare(`{"query":"analytics schema"}`)
	res, err := act.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, "no MCP tool matched") {
		t.Fatalf("a server with no loaded catalog was reported as no match:\n%s", res.Output)
	}
	if !strings.Contains(res.Output, "catalog not loaded yet") || !strings.Contains(res.Output, "billy") {
		t.Fatalf("the unloaded server is not named:\n%s", res.Output)
	}
}

// TestFindToolWithNoLoadedServerSaysNotLoaded: when no server loaded at all the
// answer is the same, not "no MCP servers are configured".
func TestFindToolWithNoLoadedServerSaysNotLoaded(t *testing.T) {
	caller := &listFailCaller{down: map[string]bool{"billy": true}}
	b := NewMCPBridge(caller, mcpProfile(map[string]config.MCPServer{"billy": mcpServer(config.MCPTrustAsk)}))
	tool, err := b.FindTool(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	act, _ := tool.Prepare(`{"query":"anything"}`)
	res, _ := act.Run(context.Background())
	if strings.Contains(res.Output, "not configured") || !strings.Contains(res.Output, "catalog not loaded yet") {
		t.Fatalf("unexpected answer:\n%s", res.Output)
	}
}

// TestFindToolStillSaysNoMatchWhenEverythingLoaded: a fully loaded catalog with
// no match keeps the plain no-match answer.
func TestFindToolStillSaysNoMatchWhenEverythingLoaded(t *testing.T) {
	b := billyBridge(config.MCPTrustAsk)
	tool, err := b.FindTool(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	act, _ := tool.Prepare(`{"query":"zebra"}`)
	res, _ := act.Run(context.Background())
	if !strings.Contains(res.Output, "no MCP tool matched") {
		t.Fatalf("unexpected answer:\n%s", res.Output)
	}
}
