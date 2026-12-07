package commands

import (
	"context"
	"strings"
	"testing"
)

// cachedCatalog is a manager that has already listed one server's tools.
type cachedCatalog struct {
	fakeMCPManager
	tools map[string][]MCPTool
}

func (c cachedCatalog) CachedTools(name string) ([]MCPTool, bool) {
	list, ok := c.tools[name]
	return list, ok
}

func readOnlyEnv(t *testing.T) (*Env, string) {
	t.Helper()
	env, path := mcpSetEnv(t)
	if code := runSet(context.Background(), env, []string{"mcp", "add", "http", "billy", "http://127.0.0.1:8080/mcp"}); code != 0 {
		t.Fatalf("add exit %d", code)
	}
	return env, path
}

// TestSetMCPReadOnlyWritesTheGlobs: /set mcp readonly replaces
// tools.read_only through the same writer as /set mcp trust, takes `all` for
// `*`, and `--none` clears the list. The live profile changes at once, so the
// next request classifies with the new globs.
func TestSetMCPReadOnlyWritesTheGlobs(t *testing.T) {
	env, path := readOnlyEnv(t)
	ctx := context.Background()

	if code := runSet(ctx, env, []string{"mcp", "readonly", "billy", "count_*", "list_*"}); code != 0 {
		t.Fatalf("readonly exit %d", code)
	}
	got, _ := env.Profile.MCPServer("billy")
	if len(got.Tools.ReadOnly) != 2 || got.Tools.ReadOnly[0] != "count_*" || got.Tools.ReadOnly[1] != "list_*" {
		t.Fatalf("live read_only %v", got.Tools.ReadOnly)
	}
	disk, _ := reloadMCP(t, path).MCPServer("billy")
	if len(disk.Tools.ReadOnly) != 2 || disk.Tools.ReadOnly[0] != "count_*" {
		t.Fatalf("saved read_only %v", disk.Tools.ReadOnly)
	}
	if !strings.Contains(readMCPFile(t, path), "# kept comment") {
		t.Fatal("the writer dropped a comment")
	}

	// A second call replaces the list.
	if code := runSet(ctx, env, []string{"mcp", "readonly", "billy", "all"}); code != 0 {
		t.Fatalf("readonly all exit %d", code)
	}
	disk, _ = reloadMCP(t, path).MCPServer("billy")
	if len(disk.Tools.ReadOnly) != 1 || disk.Tools.ReadOnly[0] != "*" {
		t.Fatalf("all saved %v, want [*]", disk.Tools.ReadOnly)
	}

	if code := runSet(ctx, env, []string{"mcp", "readonly", "billy", "--none"}); code != 0 {
		t.Fatalf("readonly --none exit %d", code)
	}
	disk, _ = reloadMCP(t, path).MCPServer("billy")
	if len(disk.Tools.ReadOnly) != 0 {
		t.Fatalf("--none left %v", disk.Tools.ReadOnly)
	}
	if strings.Contains(readMCPFile(t, path), "read_only") {
		t.Fatalf("--none left the key in the file:\n%s", readMCPFile(t, path))
	}
}

func TestSetMCPReadOnlyRefusesBadInput(t *testing.T) {
	env, path := readOnlyEnv(t)
	before := readMCPFile(t, path)
	ctx := context.Background()
	for _, args := range [][]string{
		{"mcp", "readonly"},
		{"mcp", "readonly", "billy"},
		{"mcp", "readonly", "nosuch", "*"},
		{"mcp", "readonly", "billy", "[bad"},
		{"mcp", "readonly", "billy", "--none", "count_*"},
	} {
		if code := runSet(ctx, env, args); code != 2 {
			t.Fatalf("%v: exit %d, want 2", args, code)
		}
	}
	if readMCPFile(t, path) != before {
		t.Fatal("a refused readonly call wrote the file")
	}
}

// TestSetMCPReadOnlyCompletion: the menu offers the configured servers, then
// `all`, `--none` and the tool names an earlier connection cached. It never
// connects to list them.
func TestSetMCPReadOnlyCompletion(t *testing.T) {
	env, _ := readOnlyEnv(t)
	env.MCP = cachedCatalog{
		fakeMCPManager: fakeMCPManager{},
		tools: map[string][]MCPTool{"billy": {
			{Name: "list_items"}, {Name: "count_items"}, {Name: "create_item"},
		}},
	}
	var level Choice
	for _, c := range mcpSetLevel(env) {
		if c.Value == "readonly" {
			level = c
		}
	}
	if level.Value == "" {
		t.Fatal("the /set mcp menu has no readonly entry")
	}
	servers := level.Children()
	if len(servers) != 1 || servers[0].Value != "billy" {
		t.Fatalf("servers %+v", servers)
	}
	var values []string
	for _, c := range servers[0].Children() {
		values = append(values, c.Value)
	}
	want := []string{"all", "--none", "count_items", "create_item", "list_items"}
	if strings.Join(values, ",") != strings.Join(want, ",") {
		t.Fatalf("tool level %v, want %v", values, want)
	}
}
