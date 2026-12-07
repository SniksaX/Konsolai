package turn

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
)

func billyServer(url string) config.MCPServer {
	s := config.DefaultMCPServer()
	s.Transport = config.MCPTransportHTTP
	s.URL = url
	return s
}

// TestRuntimeTakesAServerAddedAfterStart: a runtime built with no servers
// registers one the profile gains later, so a /set mcp add needs no restart.
func TestRuntimeTakesAServerAddedAfterStart(t *testing.T) {
	billy := newFakeBilly(t)
	empty := config.WithMain("http://127.0.0.1:1/v1", "test")
	rt, err := NewMCPRuntime(empty, t.TempDir(), "vtest")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	ctx := context.Background()

	added := empty
	added.MCP.Servers = map[string]config.MCPServer{"billy": billyServer(billy.URL)}
	rt.UseProfile(added)

	st := rt.Status(ctx, "billy")
	if st.State != "connected" || st.Tools != 3 {
		t.Fatalf("status after the add: %+v", st)
	}
	got, err := rt.ToolsFor(ctx, "act", false, false, nil)
	if err != nil || len(got) != 3 {
		t.Fatalf("act tools after the add: %d %v", len(got), err)
	}

	// Removing it forgets it: the next request offers nothing.
	rt.UseProfile(empty)
	if got, _ := rt.ToolsFor(ctx, "act", false, false, nil); len(got) != 0 {
		t.Fatalf("tools after the remove: %d", len(got))
	}
	if st := rt.Status(ctx, "billy"); strings.Contains(st.Err, "not configured") || st.State != "not connected" {
		t.Fatalf("status after the remove: %+v", st)
	}
}
