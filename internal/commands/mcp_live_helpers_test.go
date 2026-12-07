package commands

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SniksaX/Konsolai/internal/mcp"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// fakeBillyURL runs an in-process MCP server with three tools and no
// readOnlyHint on any of them, so every tool is unclassified.
func fakeBillyURL(t *testing.T) string {
	t.Helper()
	srv := sdk.NewServer(&sdk.Implementation{Name: "billy", Version: "0.0.1"}, nil)
	for _, tool := range [][2]string{
		{"count_items", "Count items grouped by month."},
		{"list_items", "List items with their month."},
		{"create_item", "Create one item in a month."},
	} {
		name := tool[0]
		srv.AddTool(&sdk.Tool{Name: name, Description: tool[1], InputSchema: map[string]any{"type": "object"}},
			func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
				return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: name}}}, nil
			})
	}
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	// An open MCP stream would make Close wait, and the runtime that holds it
	// is closed by a cleanup registered before this one.
	t.Cleanup(func() {
		ts.CloseClientConnections()
		ts.Close()
	})
	return ts.URL
}

// liveMCP is the commands view of a turn.MCPRuntime, shaped like the adapter
// the binary installs.
type liveMCP struct{ rt *turn.MCPRuntime }

func (a liveMCP) Known(name string) string { return a.rt.Known(name) }

func (a liveMCP) CachedToolCount(name string) (int, bool) { return a.rt.CachedToolCount(name) }

func (a liveMCP) Status(name string) MCPServerStatus {
	st := a.rt.Status(context.Background(), name)
	return MCPServerStatus{State: st.State, Tools: st.Tools, ToolsKnown: st.ToolsKnown, ToolNames: st.ToolNames, Err: st.Err}
}

func rows(list []mcp.Tool) []MCPTool {
	out := make([]MCPTool, 0, len(list))
	for _, tool := range list {
		out = append(out, MCPTool{Name: tool.Name, Description: tool.Description, ReadOnly: tool.ReadOnly})
	}
	return out
}

func (a liveMCP) Tools(ctx context.Context, name string) ([]MCPTool, error) {
	mgr := a.rt.LiveManager()
	if mgr == nil {
		return nil, errors.New("mcp: no manager")
	}
	list, err := mgr.Tools(ctx, name)
	if err != nil {
		return nil, err
	}
	return rows(list), nil
}

func (a liveMCP) CachedTools(name string) ([]MCPTool, bool) {
	mgr := a.rt.LiveManager()
	if mgr == nil {
		return nil, false
	}
	list, ok := mgr.CachedTools(name)
	return rows(list), ok
}

func (a liveMCP) Probe(ctx context.Context, name string) (MCPProbe, error) {
	start := time.Now()
	st := a.rt.Status(ctx, name)
	probe := MCPProbe{Latency: time.Since(start), Tools: st.Tools}
	if st.State != "connected" {
		return probe, errors.New(strings.TrimSpace(st.Err + " " + st.State))
	}
	return probe, nil
}

// liveMCPEnv is a /set mcp env whose runner owns a runtime built with no
// server, the way the binary starts before any /set mcp add.
func liveMCPEnv(t *testing.T) (*Env, *turn.MCPRuntime, *strings.Builder) {
	t.Helper()
	env, path := mcpSetEnv(t)
	_ = path
	var out strings.Builder
	env.Out = &out
	env.Err = &out
	rt, err := turn.NewMCPRuntime(env.Profile, t.TempDir(), "vtest")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	env.Runner = &turn.Runner{Profile: env.Profile, MCPRuntime: rt}
	env.MCP = liveMCP{rt: rt}
	return env, rt, &out
}
