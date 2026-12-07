package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/mcp"
)

func billyBridge(trust string, readOnly ...string) *MCPBridge {
	caller := &fakeMCPCaller{tools: map[string][]mcp.Tool{
		"billy": {
			mcpToolFake("count_items", "Count items grouped by month.", false),
			mcpToolFake("list_items", "List items with their month.", false),
			mcpToolFake("create_item", "Create one item in a month.", false),
		},
	}}
	s := mcpServer(trust)
	s.Tools.ReadOnly = readOnly
	return NewMCPBridge(caller, mcpProfile(map[string]config.MCPServer{"billy": s}))
}

// TestCatalogReportsWhatTrustHides: under trust read_only the unclassified
// tools are not exposed, and the catalog says how many and why, per server.
func TestCatalogReportsWhatTrustHides(t *testing.T) {
	exposed, hidden, err := billyBridge(config.MCPTrustReadOnly).Catalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(exposed) != 0 {
		t.Fatalf("exposed %d tools under trust read_only", len(exposed))
	}
	if len(hidden) != 1 || hidden[0].Server != "billy" || hidden[0].Count != 3 || !strings.Contains(hidden[0].Reason, "trust read_only") {
		t.Fatalf("hidden %+v", hidden)
	}

	// A read_only glob classifies two of them: only the third stays hidden.
	exposed, hidden, err = billyBridge(config.MCPTrustReadOnly, "count_*", "list_*").Catalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(exposed) != 2 || len(hidden) != 1 || hidden[0].Count != 1 {
		t.Fatalf("exposed %d hidden %+v", len(exposed), hidden)
	}

	// Under trust ask nothing is hidden by trust.
	exposed, hidden, _ = billyBridge(config.MCPTrustAsk).Catalog(context.Background())
	if len(exposed) != 3 || len(hidden) != 0 {
		t.Fatalf("ask: exposed %d hidden %+v", len(exposed), hidden)
	}
}

func TestMCPHiddenNoteNamesServerCountReasonAndFix(t *testing.T) {
	note := MCPHiddenNote([]MCPHidden{{Server: "billy", Count: 3, Reason: "trust read_only: not classified read-only"}})
	for _, want := range []string{"billy", "3 tools", "trust read_only", "/set mcp readonly billy '*'"} {
		if !strings.Contains(note, want) {
			t.Fatalf("note misses %q:\n%s", want, note)
		}
	}
	if MCPHiddenNote(nil) != "" {
		t.Fatal("a note without hidden tools must be empty")
	}
}

// TestFindToolExplainsHiddenTools: a search that matches nothing answers with
// the reason the server's tools are hidden, not "no MCP tool matched". With
// nothing visible at all it still answers, with the same reason.
func TestFindToolExplainsHiddenTools(t *testing.T) {
	bridge := billyBridge(config.MCPTrustReadOnly)
	_, hidden, _ := bridge.Catalog(context.Background())
	for name, entries := range map[string][]MCPExposed{"nothing visible": nil} {
		tool := bridge.FindToolFor(entries, hidden...)
		act, _ := tool.Prepare(`{"query":"count items per month"}`)
		res, err := act.Run(context.Background())
		if err != nil || res.IsError {
			t.Fatalf("%s: %+v %v", name, res, err)
		}
		if strings.Contains(res.Output, "no MCP tool matched") || strings.Contains(res.Output, "no MCP servers are configured") {
			t.Fatalf("%s: the reason is missing:\n%s", name, res.Output)
		}
		for _, want := range []string{"billy", "3 tools", "trust read_only", "/set mcp readonly billy '*'"} {
			if !strings.Contains(res.Output, want) {
				t.Fatalf("%s: output misses %q:\n%s", name, want, res.Output)
			}
		}
	}

	// A visible tool that matches is listed as before.
	visible := billyBridge(config.MCPTrustReadOnly, "count_*")
	exposed, hid, _ := visible.Catalog(context.Background())
	tool := visible.FindToolFor(exposed, hid...)
	act, _ := tool.Prepare(`{"query":"count"}`)
	res, _ := act.Run(context.Background())
	if !strings.Contains(res.Output, "billy__count_items") {
		t.Fatalf("a match is not listed:\n%s", res.Output)
	}
	// A query that matches nothing visible gets the reason for the hidden two.
	act, _ = tool.Prepare(`{"query":"create"}`)
	res, _ = act.Run(context.Background())
	if strings.Contains(res.Output, "no MCP tool matched") || !strings.Contains(res.Output, "2 tools") {
		t.Fatalf("no reason for the hidden tools:\n%s", res.Output)
	}
}

// TestFindToolCapsAtThreeCalls: the fourth search of a turn is refused, and a
// near-identical query is answered "already searched" without using a search.
func TestFindToolCapsAtThreeCalls(t *testing.T) {
	bridge := billyBridge(config.MCPTrustAsk)
	exposed, hidden, _ := bridge.Catalog(context.Background())
	tool := bridge.FindToolFor(exposed, hidden...)
	run := func(q string) (string, []Tool) {
		act, _ := tool.Prepare(`{"query":"` + q + `"}`)
		res, err := act.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var found []Tool
		if d, ok := act.(Discoverer); ok {
			found = d.DiscoveredTools()
		}
		return res.Output, found
	}

	out, found := run("count items")
	if !strings.Contains(out, "billy__count_items") || len(found) == 0 {
		t.Fatalf("first search:\n%s", out)
	}
	// Same words in another order and case, and a subset, are the same search.
	for _, q := range []string{"Items COUNT", "count"} {
		out, found = run(q)
		if !strings.Contains(out, "already searched") || len(found) != 0 {
			t.Fatalf("%q was searched again:\n%s", q, out)
		}
	}
	// A near-identical query does not use up a search. Two more different
	// searches reach the cap of three.
	for q, want := range map[string]string{"create": "billy__create_item", "list month": "billy__list_items"} {
		out, _ = run(q)
		if !strings.Contains(out, want) {
			t.Fatalf("search %q was refused early:\n%s", q, out)
		}
	}
	out, found = run("billy")
	if !strings.Contains(out, "already searched") || !strings.Contains(out, "3") || len(found) != 0 {
		t.Fatalf("the fourth search ran:\n%s", out)
	}
}

// TestBridgeToolsAreMCPBacked: the tools the bridge builds carry the marker the
// agent uses to keep them in a step narrowed to the changing tools.
func TestBridgeToolsAreMCPBacked(t *testing.T) {
	exposed, _, err := billyBridge(config.MCPTrustAsk).Catalog(context.Background())
	if err != nil || len(exposed) == 0 {
		t.Fatalf("exposed %d %v", len(exposed), err)
	}
	for _, e := range exposed {
		m, ok := e.Tool.(MCPBacked)
		if !ok || !m.MCPBacked() {
			t.Fatalf("%s is not marked MCP-backed", e.Exposed)
		}
	}
}
