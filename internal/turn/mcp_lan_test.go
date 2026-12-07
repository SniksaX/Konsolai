package turn

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// lanAddress is a non-loopback IPv4 address of this machine, or "".
func lanAddress() string {
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() {
			return ipn.IP.String()
		}
	}
	return ""
}

// TestColdSessionWithTheModelOnAnotherHost: the main model answers on the
// machine's LAN address, billy (trust read_only, tools.read_only *) and a
// 14-tool fs server stay on loopback, the session is fresh. The first prompt
// still runs as a lookup with the billy tools, and both calls reach billy.
func TestColdSessionWithTheModelOnAnotherHost(t *testing.T) {
	host := lanAddress()
	if host == "" {
		t.Skip("no LAN address on this machine")
	}
	p := &mcpProvider{script: []llm.Message{
		{Role: llm.RoleAssistant, Content: routerSaysAct},
		matrixCall("c1", "billy__analytics_schema", `{}`),
		matrixCall("c2", "billy__analytics_query", `{"q":"count tickets per priority"}`),
		finishCall("done"),
	}}
	r, _, billy := twoServerRunnerN(t, p, 14)
	r.Client = p.clientOn(t, host)
	r.Profile.SetMain(r.Client.Endpoint(), "test", false)
	b := r.Profile.MCP.Servers["billy"]
	b.Trust = config.MCPTrustReadOnly
	r.Profile.MCP.Servers["billy"] = b
	res := routedTurn(t, r, billyPrompt)
	if res.ExitCode != 0 || res.Intent != "lookup" {
		t.Fatalf("exit %d intent %q reason %q", res.ExitCode, res.Intent, res.Reason)
	}
	if got := strings.Join(billy.Calls(), ","); got != "analytics_schema,analytics_query" {
		t.Fatalf("calls that reached billy: %q", got)
	}
}

// TestColdSessionWaitsForASlowNamedServer: billy takes longer to start than the
// warm-up bound allows an unnamed server, but the request names it, so routing
// waits for it (up to its own timeout) and the first prompt runs as a lookup
// with the billy tools. A slow fs server must not starve billy of the time.
func TestColdSessionWaitsForASlowNamedServer(t *testing.T) {
	host := lanAddress()
	if host == "" {
		t.Skip("no LAN address on this machine")
	}
	old := mcpWarmTimeout
	mcpWarmTimeout = 100 * time.Millisecond
	t.Cleanup(func() { mcpWarmTimeout = old })
	p := &mcpProvider{script: []llm.Message{
		{Role: llm.RoleAssistant, Content: routerSaysAct},
		matrixCall("c1", "billy__analytics_schema", `{}`),
		matrixCall("c2", "billy__analytics_query", `{"q":"count tickets per priority"}`),
		finishCall("done"),
	}}
	r, _, billy := twoServerRunnerSlow(t, p, 14, 600*time.Millisecond)
	r.Client = p.clientOn(t, host)
	r.Profile.SetMain(r.Client.Endpoint(), "test", false)
	b := r.Profile.MCP.Servers["billy"]
	b.Trust = config.MCPTrustReadOnly
	r.Profile.MCP.Servers["billy"] = b
	res := routedTurn(t, r, billyPrompt)
	if res.ExitCode != 0 || res.Intent != "lookup" {
		t.Fatalf("exit %d intent %q reason %q", res.ExitCode, res.Intent, res.Reason)
	}
	if got := strings.Join(billy.Calls(), ","); got != "analytics_schema,analytics_query" {
		t.Fatalf("calls that reached billy: %q", got)
	}
}

// TestUnloadedServerIsNamedToTheModel: billy cannot finish its handshake inside
// its own timeout. The turn still offers mcp_find_tool, the system prompt says
// the catalog is not loaded yet, and a search answers the same, never "no MCP
// tool matched".
func TestUnloadedServerIsNamedToTheModel(t *testing.T) {
	p := &mcpProvider{script: []llm.Message{
		matrixCall("f1", "mcp_find_tool", `{"query":"analytics"}`),
		finishCall("billy is not loaded"),
	}}
	r, _, _ := twoServerRunnerSlow(t, p, 8, 700*time.Millisecond)
	b := r.Profile.MCP.Servers["billy"]
	b.TimeoutMS = 150
	r.Profile.MCP.Servers["billy"] = b
	res := r.RunTurn(context.Background(), Request{Text: billyPrompt, Intent: "act", Yes: true, Cwd: t.TempDir(), New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	reqs := p.requests()
	if len(reqs) < 2 {
		t.Fatalf("%d requests", len(reqs))
	}
	if !hasTool(reqs[0].toolNames(), "mcp_find_tool") {
		t.Fatalf("the find tool is not offered: %v", reqs[0].toolNames())
	}
	if !strings.Contains(reqs[0].text(), "catalog not loaded yet for server billy") {
		t.Fatal("the system prompt does not say the billy catalog is not loaded")
	}
	got := reqs[1].lastToolResult()
	if strings.Contains(got, "no MCP tool matched") || !strings.Contains(got, "catalog not loaded yet") {
		t.Fatalf("the search answered %q", got)
	}
}
