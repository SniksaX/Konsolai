package turn

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// billyRunner is a runner whose profile has the fake billy server under the
// given trust, with an MCP runtime built from it.
func billyRunner(t *testing.T, p *mcpProvider, billy *fakeBilly, trust string, readOnly ...string) *Runner {
	t.Helper()
	r := testRunner(t, p.client(t), autoConfirm{})
	s := billyServer(billy.URL)
	s.Trust = trust
	s.Tools.ReadOnly = readOnly
	r.Profile.MCP.Servers = map[string]config.MCPServer{"billy": s}
	rt, err := NewMCPRuntime(r.Profile, t.TempDir(), "vtest")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	r.MCPRuntime = rt
	return r
}

func lookupBilly(t *testing.T, r *Runner, text string) Result {
	t.Helper()
	return r.RunTurn(context.Background(), Request{Text: text, Intent: "lookup", Yes: true, Cwd: t.TempDir(), New: true})
}

func hasTool(names []string, want string) bool {
	for _, n := range names {
		if n == want {
			return true
		}
	}
	return false
}

// TestHiddenMCPToolsAreNamedToTheModel: when trust hides a server's tools the
// turn context says which server, how many and why, and mcp_find_tool answers
// with that reason instead of "no MCP tool matched".
func TestHiddenMCPToolsAreNamedToTheModel(t *testing.T) {
	billy := newFakeBilly(t)
	p := &mcpProvider{script: []llm.Message{
		matrixCall("f1", "mcp_find_tool", `{"query":"how many items per month"}`),
		finishCall("the tools are hidden"),
	}}
	r := billyRunner(t, p, billy, config.MCPTrustReadOnly)
	if res := lookupBilly(t, r, "How many items per month do we have? in billy"); res.ExitCode != 0 {
		t.Fatalf("exit %d: %s", res.ExitCode, res.Reason)
	}
	reqs := p.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d model requests, want 2", len(reqs))
	}
	if !hasTool(reqs[0].toolNames(), "mcp_find_tool") {
		t.Fatalf("mcp_find_tool is not offered when every tool is hidden: %v", reqs[0].toolNames())
	}
	first := reqs[0].text()
	for _, want := range []string{"MCP tools hidden this turn", "server billy", "3 tools", "trust read_only", "/set mcp readonly billy '*'"} {
		if !strings.Contains(first, want) {
			t.Fatalf("the turn context misses %q:\n%s", want, first)
		}
	}
	found := reqs[1].lastToolResult()
	if strings.Contains(found, "no MCP tool matched") || !strings.Contains(found, "trust read_only") || !strings.Contains(found, "/set mcp readonly billy '*'") {
		t.Fatalf("mcp_find_tool result:\n%s", found)
	}
	if calls := billy.Calls(); len(calls) != 0 {
		t.Fatalf("a hidden tool was called: %v", calls)
	}
}

// TestLookupNamesTheToolsItDoesNotOffer: under trust ask a lookup turn offers
// no unclassified tool, and says so with the same fix.
func TestLookupNamesTheToolsItDoesNotOffer(t *testing.T) {
	billy := newFakeBilly(t)
	p := &mcpProvider{script: []llm.Message{finishCall("nothing to call")}}
	r := billyRunner(t, p, billy, config.MCPTrustAsk)
	if res := lookupBilly(t, r, "How many items per month do we have? in billy"); res.ExitCode != 0 {
		t.Fatalf("exit %d: %s", res.ExitCode, res.Reason)
	}
	first := p.requests()[0]
	for _, name := range first.toolNames() {
		if strings.HasPrefix(name, "billy__") {
			t.Fatalf("a lookup turn offers the unclassified tool %s", name)
		}
	}
	text := first.text()
	for _, want := range []string{"server billy", "3 tools", "lookup turn", "/set mcp readonly billy '*'"} {
		if !strings.Contains(text, want) {
			t.Fatalf("the turn context misses %q:\n%s", want, text)
		}
	}
}
