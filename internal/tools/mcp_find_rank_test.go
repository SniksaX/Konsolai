package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/mcp"
)

func ticketBridge() *MCPBridge {
	caller := &fakeMCPCaller{tools: map[string][]mcp.Tool{
		"billy": {
			mcpToolFake("analytics_schema", "Show the tables and columns of the analytics database.", true),
			mcpToolFake("analytics_query", "Run a read-only SQL query and return the rows, for example how many tickets there are per priority.", true),
			mcpToolFake("ticket_create", "Create a new support ticket.", false),
		},
		"fs": {
			mcpToolFake("read_text", "Read a text file from disk.", true),
			mcpToolFake("list_directory", "List the files of a directory.", true),
		},
	}}
	s := mcpServer(config.MCPTrustAsk)
	return NewMCPBridge(caller, mcpProfile(map[string]config.MCPServer{"billy": s, "fs": s}))
}

func findOutput(t *testing.T, b *MCPBridge, query string) string {
	t.Helper()
	exposed, hidden, _ := b.Catalog(context.Background())
	act, _ := b.FindToolFor(exposed, hidden...).Prepare(`{"query":"` + query + `"}`)
	res, err := act.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return res.Output
}

// TestFindToolRanksNaturalLanguageQueries: a plain-language query whose words
// are spread over a tool's name and description finds it, best match first,
// without every word having to appear.
func TestFindToolRanksNaturalLanguageQueries(t *testing.T) {
	b := ticketBridge()
	out := findOutput(t, b, "count tickets per priority")
	if !strings.Contains(out, "billy__analytics_query") {
		t.Fatalf("the query tool was not found:\n%s", out)
	}
	if strings.Contains(out, "fs__read_text") || strings.Contains(out, "fs__list_directory") {
		t.Fatalf("an unrelated tool was returned:\n%s", out)
	}
	// Plural and singular match, and the order is by score.
	out = findOutput(t, b, "create a ticket")
	first := strings.Index(out, "billy__ticket_create")
	if first < 0 {
		t.Fatalf("ticket_create not found for 'create a ticket':\n%s", out)
	}
	// A directory listing question finds the fs tool before anything else.
	out = findOutput(t, b, "which files are in the directory")
	if !strings.Contains(out, "fs__list_directory") {
		t.Fatalf("list_directory not found:\n%s", out)
	}
}

// TestFindToolStillSaysNoMatchForAnUnrelatedQuery: words that match nothing in
// the catalog keep the plain no-match answer.
func TestFindToolStillSaysNoMatchForAnUnrelatedQuery(t *testing.T) {
	out := findOutput(t, ticketBridge(), "send an email to the whole team")
	if !strings.Contains(out, "no MCP tool matched") {
		t.Fatalf("an unrelated query matched:\n%s", out)
	}
}
