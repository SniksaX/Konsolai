package turn

import (
	"context"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/mcp"
	"github.com/SniksaX/Konsolai/internal/tools"
)

type countingMCP struct {
	mu    sync.Mutex
	lists map[string]int
}

func (c *countingMCP) Tools(_ context.Context, server string) ([]mcp.Tool, error) {
	c.mu.Lock()
	c.lists[server]++
	c.mu.Unlock()
	return []mcp.Tool{{Name: "tool", Description: "d", ReadOnly: false}}, nil
}

func (c *countingMCP) Call(context.Context, string, string, map[string]any) (mcp.Result, error) {
	return mcp.Result{}, nil
}

func privateProfile() config.Config {
	p := config.Builtin()
	p.Models["remote"] = config.Model{Endpoint: "http://203.0.113.9/v1", Model: "m"}
	p.Roles.Main = "remote"
	priv := config.DefaultMCPServer()
	priv.Transport = "stdio"
	priv.Command = "x"
	priv.Private = true
	pub := config.DefaultMCPServer()
	pub.Transport = "stdio"
	pub.Command = "y"
	p.MCP.Servers = map[string]config.MCPServer{"priv": priv, "pub": pub}
	return p
}

func TestPrivateServerRefusedWhenMainRemote(t *testing.T) {
	profile := privateProfile()
	caller := &countingMCP{lists: map[string]int{}}
	rt := &MCPRuntime{Profile: profile, Bridge: tools.NewMCPBridge(caller, profile), MaxInline: 15}
	prompts := 0
	confirmed, err := rt.ToolsFor(context.Background(), "build", true, false, func(string) (bool, error) {
		prompts++
		return false, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if prompts != 1 {
		t.Fatalf("prompts %d", prompts)
	}
	if caller.lists["priv"] != 0 {
		t.Fatalf("private server was queried before the answer: %v", caller.lists)
	}
	if len(confirmed) != 1 {
		t.Fatalf("tools %v", confirmed)
	}
	// Refusal is remembered: no second prompt, still no private list.
	if _, err := rt.ToolsFor(context.Background(), "build", true, false, func(string) (bool, error) {
		prompts++
		return false, nil
	}); err != nil {
		t.Fatal(err)
	}
	if prompts != 1 || caller.lists["priv"] != 0 {
		t.Fatalf("prompts %d lists %v", prompts, caller.lists)
	}
}

func TestPrivateServerAllowedOnceByExplicitConfirm(t *testing.T) {
	profile := privateProfile()
	caller := &countingMCP{lists: map[string]int{}}
	rt := &MCPRuntime{Profile: profile, Bridge: tools.NewMCPBridge(caller, profile), MaxInline: 15}
	prompts := 0
	allowed, err := rt.ToolsFor(context.Background(), "build", true, false, func(string) (bool, error) {
		prompts++
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if prompts != 1 || caller.lists["priv"] != 1 || len(allowed) != 2 {
		t.Fatalf("prompts %d lists %v tools %d", prompts, caller.lists, len(allowed))
	}
	if _, err := rt.ToolsFor(context.Background(), "build", true, false, nil); err != nil {
		t.Fatal(err)
	}
	if prompts != 1 {
		t.Fatalf("allow decision not remembered: %d prompts", prompts)
	}
	caller2 := &countingMCP{lists: map[string]int{}}
	rt2 := &MCPRuntime{Profile: profile, Bridge: tools.NewMCPBridge(caller2, profile), MaxInline: 15}
	if _, err := rt2.ToolsFor(context.Background(), "build", true, false, func(string) (bool, error) {
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if caller2.lists["priv"] != 1 {
		t.Fatalf("explicit confirm did not allow the private server: %v", caller2.lists)
	}
}

// TestPrivateServerIsAskedInEachChat runs two chats on one MCP runtime.
func TestPrivateServerIsAskedInEachChat(t *testing.T) {
	remote, ctx := privateProfile(), context.Background()
	caller := &countingMCP{lists: map[string]int{}}
	rt := &MCPRuntime{Profile: remote, Bridge: tools.NewMCPBridge(caller, remote), MaxInline: 15}
	rt.SetRuntime(corestate.New(corestate.Options{PerChat: true}))
	asked := 0
	answer := func(yes bool, err error) func(string) (bool, error) {
		return func(string) (bool, error) { asked++; return yes, err }
	}
	offered := func(chat string, confirm func(string) (bool, error)) bool {
		t.Helper()
		before := caller.lists["priv"]
		if _, _, _, err := rt.ToolsForCatalog(ctx, chat, "build", true, false, confirm); err != nil {
			t.Fatal(err)
		}
		return caller.lists["priv"] > before
	}
	if !offered("a", answer(true, nil)) || offered("b", answer(false, nil)) || asked != 2 {
		t.Fatalf("each chat has its own question: asked %d times", asked)
	}
	if !offered("a", answer(false, nil)) || offered("b", answer(true, nil)) || asked != 2 {
		t.Fatalf("an answer counts for its chat: asked %d times", asked)
	}
	if offered("c", answer(true, context.Canceled)) || !offered("c", answer(true, nil)) || asked != 4 {
		t.Fatalf("a stop is no answer: asked %d times", asked)
	}
	if offered("", answer(true, nil)) || asked != 4 {
		t.Fatal("a call without a chat got a private server")
	}

	// A chat with a model on this machine has put its settings into the runtime
	// by now. The chat with the remote model still sees no private server.
	local := privateProfile()
	local.Roles.Main = config.Builtin().Roles.Main
	rt.UseProfile(local)
	for _, e := range rt.WarmCatalogNotify(ctx, "d", true, "", nil) {
		if e.Server == "priv" {
			t.Fatal("a private server was listed for a chat that never allowed it")
		}
	}
	warmed := false
	for _, e := range rt.WarmCatalogNotify(ctx, "a", true, "", nil) {
		warmed = warmed || e.Server == "priv"
	}
	if !warmed {
		t.Fatal("the chat that allowed the server does not get it")
	}
}
