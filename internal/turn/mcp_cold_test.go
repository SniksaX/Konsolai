package turn

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// fakeMCP is an in-process MCP server with the given tool names and no
// readOnlyHint, recording which tools ran.
type fakeMCP struct {
	URL   string
	mu    sync.Mutex
	calls []string
}

func newFakeMCP(t *testing.T, name string, toolNames ...string) *fakeMCP {
	t.Helper()
	return newFakeMCPDelayed(t, name, 0, toolNames...)
}

// newFakeMCPDelayed is newFakeMCP whose first request (the handshake) waits for
// delay, like a server that is slow to start.
func newFakeMCPDelayed(t *testing.T, name string, delay time.Duration, toolNames ...string) *fakeMCP {
	t.Helper()
	f := &fakeMCP{}
	srv := sdk.NewServer(&sdk.Implementation{Name: name, Version: "0.0.1"}, nil)
	for _, tn := range toolNames {
		tn := tn
		srv.AddTool(&sdk.Tool{
			Name:        tn,
			Description: fmt.Sprintf("%s tool %s", name, tn),
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}},
		}, func(_ context.Context, _ *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			f.mu.Lock()
			f.calls = append(f.calls, tn)
			f.mu.Unlock()
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: tn + " ok"}}}, nil
		})
	}
	inner := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil)
	var first sync.Once
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first.Do(func() { time.Sleep(delay) })
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		ts.CloseClientConnections()
		ts.Close()
	})
	f.URL = ts.URL
	return f
}

func (f *fakeMCP) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// twoServerRunner is a runner with an "fs" server of eight unclassified tools
// and a "billy" server of three tools marked read-only by tools.read_only *.
// Nothing has listed either server's tools yet: the catalog cache is empty.
func twoServerRunner(t *testing.T, p *mcpProvider) (*Runner, *fakeMCP, *fakeMCP) {
	return twoServerRunnerN(t, p, 8)
}

// twoServerRunnerN is twoServerRunner with fsTools tools on the fs server; more
// than max_inline_tools in total puts the catalog behind mcp_find_tool.
func twoServerRunnerN(t *testing.T, p *mcpProvider, fsTools int) (*Runner, *fakeMCP, *fakeMCP) {
	return twoServerRunnerSlow(t, p, fsTools, 0)
}

// twoServerRunnerSlow is twoServerRunnerN with a billy server whose handshake
// takes billyDelay.
func twoServerRunnerSlow(t *testing.T, p *mcpProvider, fsTools int, billyDelay time.Duration) (*Runner, *fakeMCP, *fakeMCP) {
	t.Helper()
	names := make([]string, 0, fsTools)
	for i := 0; i < fsTools; i++ {
		names = append(names, fmt.Sprintf("fs_op_%02d", i))
	}
	fs := newFakeMCP(t, "fs", names...)
	billy := newFakeMCPDelayed(t, "billy", billyDelay, "analytics_schema", "analytics_query", "analytics_export")
	r := testRunner(t, p.client(t), autoConfirm{})
	fsServer := billyServer(fs.URL)
	billyConf := billyServer(billy.URL)
	billyConf.Trust = config.MCPTrustAsk
	billyConf.Tools.ReadOnly = []string{"*"}
	r.Profile.MCP.Servers = map[string]config.MCPServer{"fs": fsServer, "billy": billyConf}
	rt, err := NewMCPRuntime(r.Profile, t.TempDir(), "vtest")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	r.MCPRuntime = rt
	return r, fs, billy
}

const routerSaysAct = `{"intent":"act","language":"en","reason":"tool use","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`

const billyPrompt = "Use the billy MCP tools. Call analytics_schema first, then run an analytics_query that counts tickets per priority."

// TestColdSessionRoutesANamedReadOnlyServerToLookup: two servers, an empty
// catalog cache, a router that says act. The request names billy as a whole
// word and every billy tool is read-only, so the turn runs as a lookup with the
// billy tools in the tools array, and both calls reach the server.
func TestColdSessionRoutesANamedReadOnlyServerToLookup(t *testing.T) {
	p := &mcpProvider{script: []llm.Message{
		{Role: llm.RoleAssistant, Content: routerSaysAct},
		matrixCall("c1", "billy__analytics_schema", `{}`),
		matrixCall("c2", "billy__analytics_query", `{"q":"count tickets per priority"}`),
		finishCall("done"),
	}}
	r, _, billy := twoServerRunner(t, p)
	if n, ok := r.MCPRuntime.CachedToolCount("billy"); ok {
		t.Fatalf("the cache is not empty: %d", n)
	}
	res := routedTurn(t, r, billyPrompt)
	if res.ExitCode != 0 || res.Intent != "lookup" {
		t.Fatalf("exit %d intent %q reason %q", res.ExitCode, res.Intent, res.Reason)
	}
	if got := billy.Calls(); strings.Join(got, ",") != "analytics_schema,analytics_query" {
		t.Fatalf("calls that reached billy: %v", got)
	}
	reqs := p.requests()
	for _, name := range []string{"billy__analytics_schema", "billy__analytics_query", "billy__analytics_export"} {
		if !hasTool(reqs[1].toolNames(), name) {
			t.Fatalf("the first step does not offer %s: %v", name, reqs[1].toolNames())
		}
	}
}

// TestForcedIntentIsNotLoweredByTheMCPFloor: a forced act stays act even when
// the request names a server whose tools are all read-only.
func TestForcedIntentIsNotLoweredByTheMCPFloor(t *testing.T) {
	p := &mcpProvider{script: []llm.Message{
		matrixCall("c1", "billy__analytics_schema", `{}`),
		finishCall("done"),
	}}
	r, _, _ := twoServerRunner(t, p)
	res := r.RunTurn(context.Background(), Request{Text: billyPrompt, Intent: "act", Yes: true, Cwd: t.TempDir(), New: true})
	if res.Intent != "act" {
		t.Fatalf("a forced intent was changed to %q", res.Intent)
	}
}
