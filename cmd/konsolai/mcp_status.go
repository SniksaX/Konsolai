package main

import (
	"context"
	"errors"
	"time"

	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/mcp"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// mcpStatusAdapter maps the turn-owned MCP runtime to the commands status
// contract. It is display-only: no value, command line or header ever leaves
// the manager unredacted here.
type mcpStatusAdapter struct {
	rt *turn.MCPRuntime
}

// CachedToolCount reports the tool count already known for one server without
// connecting it, so /mcp list stays lazy.
func (a mcpStatusAdapter) CachedToolCount(name string) (int, bool) {
	if a.rt == nil {
		return 0, false
	}
	return a.rt.CachedToolCount(name)
}

func (a mcpStatusAdapter) Known(name string) string {
	if a.rt == nil {
		return "not connected"
	}
	return a.rt.Known(name)
}

// Tools lists one server's tool catalog for /mcp tools. The command redacts
// the description and never prints a value.
func (a mcpStatusAdapter) Tools(ctx context.Context, name string) ([]commands.MCPTool, error) {
	mgr := a.rt.LiveManager()
	if mgr == nil {
		return nil, errors.New("mcp: no manager")
	}
	mgr.Retry(name)
	list, err := mgr.Tools(ctx, name)
	if err != nil {
		return nil, err
	}
	return mcpToolRows(list), nil
}

// CachedTools lists the tools an earlier connection cached, for completion. It
// never connects.
func (a mcpStatusAdapter) CachedTools(name string) ([]commands.MCPTool, bool) {
	mgr := a.rt.LiveManager()
	if mgr == nil {
		return nil, false
	}
	list, ok := mgr.CachedTools(name)
	if !ok {
		return nil, false
	}
	return mcpToolRows(list), true
}

func mcpToolRows(list []mcp.Tool) []commands.MCPTool {
	out := make([]commands.MCPTool, 0, len(list))
	for _, tool := range list {
		out = append(out, commands.MCPTool{
			Name:        tool.Name,
			Description: tool.Description,
			ReadOnly:    tool.ReadOnly,
		})
	}
	return out
}

// Probe times one connect-and-list for /mcp test.
func (a mcpStatusAdapter) Probe(ctx context.Context, name string) (commands.MCPProbe, error) {
	if a.rt == nil {
		return commands.MCPProbe{}, errors.New("mcp: no manager")
	}
	start := time.Now()
	status := a.rt.Status(ctx, name)
	probe := commands.MCPProbe{Latency: time.Since(start), Tools: status.Tools}
	if status.State != "connected" {
		msg := status.Err
		if msg == "" {
			msg = status.State
		}
		return probe, errors.New(msg)
	}
	return probe, nil
}

func (a mcpStatusAdapter) Status(name string) commands.MCPServerStatus {
	if a.rt == nil {
		return commands.MCPServerStatus{State: "not connected"}
	}
	st := a.rt.Status(context.Background(), name)
	return commands.MCPServerStatus{
		State:      st.State,
		Tools:      st.Tools,
		ToolsKnown: st.ToolsKnown,
		ToolNames:  st.ToolNames,
		Err:        st.Err,
		MissingEnv: st.MissingEnv,
	}
}
