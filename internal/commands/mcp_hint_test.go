package commands

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
)

const billyFix = "/set mcp readonly billy '*'"

// TestMCPToolsShowsClassReasonAndTheFix: every tool of a server whose tools
// carry no readOnlyHint is unclassified, the output says why, and one line
// gives the exact command that fixes it. After the fix the same tools read as
// read-only by glob and the line is gone.
func TestMCPToolsShowsClassReasonAndTheFix(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	env, _, out := liveMCPEnv(t)
	ctx := context.Background()
	if code := runSet(ctx, env, []string{"mcp", "add", "http", "billy", fakeBillyURL(t)}); code != 0 {
		t.Fatalf("add exit %d: %s", code, out.String())
	}

	out.Reset()
	if code := runMCP(ctx, env, []string{"tools", "billy"}); code != 0 {
		t.Fatalf("/mcp tools exit %d: %s", code, out.String())
	}
	text := out.String()
	for _, tool := range []string{"count_items", "list_items", "create_item"} {
		row := lineWith(text, tool)
		if !strings.Contains(row, "unclassified") || !strings.Contains(row, "no hint, no read_only glob") {
			t.Fatalf("%s row: %q", tool, row)
		}
	}
	if strings.Count(text, "hint:") != 1 || !strings.Contains(text, billyFix) {
		t.Fatalf("want one hint line with %q:\n%s", billyFix, text)
	}

	if code := runSet(ctx, env, []string{"mcp", "readonly", "billy", "all"}); code != 0 {
		t.Fatalf("readonly exit %d", code)
	}
	out.Reset()
	if code := runMCP(ctx, env, []string{"tools", "billy"}); code != 0 {
		t.Fatalf("/mcp tools exit %d", code)
	}
	text = out.String()
	row := lineWith(text, "count_items")
	if !strings.Contains(row, "read-only") || !strings.Contains(row, "read_only glob *") || strings.Contains(row, "unclassified") {
		t.Fatalf("count_items after the fix: %q", row)
	}
	if strings.Contains(text, "hint:") {
		t.Fatalf("the hint stays after the fix:\n%s", text)
	}
}

// TestMCPToolsHintUnderTrustReadOnlyNamesTheHiding: under trust read_only the
// unclassified tools are hidden, and the hint says so.
func TestMCPToolsHintUnderTrustReadOnlyNamesTheHiding(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	env, _, out := liveMCPEnv(t)
	ctx := context.Background()
	if code := runSet(ctx, env, []string{"mcp", "add", "http", "billy", fakeBillyURL(t)}); code != 0 {
		t.Fatalf("add exit %d", code)
	}
	if code := runSet(ctx, env, []string{"mcp", "trust", "billy", config.MCPTrustReadOnly}); code != 0 {
		t.Fatalf("trust exit %d", code)
	}
	out.Reset()
	if code := runMCP(ctx, env, []string{"tools", "billy"}); code != 0 {
		t.Fatalf("/mcp tools exit %d", code)
	}
	text := out.String()
	row := lineWith(text, "count_items")
	if !strings.Contains(row, "hidden") || !strings.Contains(row, "trust read_only") || !strings.Contains(row, "unclassified") {
		t.Fatalf("count_items row: %q", row)
	}
	hint := lineWith(text, "hint:")
	if !strings.Contains(hint, "hidden") || !strings.Contains(hint, billyFix) {
		t.Fatalf("hint %q", hint)
	}
}

// TestMCPHintAfterAddAndTest: the same hint follows /set mcp add and /mcp test,
// the two places a user first meets a new server.
func TestMCPHintAfterAddAndTest(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	env, _, out := liveMCPEnv(t)
	ctx := context.Background()
	if code := runSet(ctx, env, []string{"mcp", "add", "http", "billy", fakeBillyURL(t)}); code != 0 {
		t.Fatalf("add exit %d: %s", code, out.String())
	}
	if !strings.Contains(out.String(), billyFix) {
		t.Fatalf("no hint after /set mcp add:\n%s", out.String())
	}
	out.Reset()
	if code := runMCP(ctx, env, []string{"test", "billy"}); code != 0 {
		t.Fatalf("/mcp test exit %d: %s", code, out.String())
	}
	if !strings.Contains(out.String(), billyFix) {
		t.Fatalf("no hint after /mcp test:\n%s", out.String())
	}
}

// TestMCPToolsIgnoredHintUnderAsk: a readOnlyHint is trusted only under
// read_only and auto, and the row says when it is ignored.
func TestMCPToolsIgnoredHintUnderAsk(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	env, out := mcpInspectEnv(t)
	in := mcpInspectInspector()
	in.catalog["docs"] = []MCPTool{{Name: "peek", Description: "Peek", ReadOnly: true}}
	env.MCP = in
	if code := runMCP(context.Background(), env, []string{"tools", "docs"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	row := lineWith(out.String(), "peek")
	if !strings.Contains(row, "unclassified") || !strings.Contains(row, "hint ignored (trust ask)") {
		t.Fatalf("peek row: %q", row)
	}
}
