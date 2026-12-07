package commands

import (
	"context"
	"strings"
	"testing"
)

// TestSetMCPAddNeedsNoRestart: /set mcp add registers the server in the live
// runtime, so /mcp tools finds it at once and nothing says "not configured".
func TestSetMCPAddNeedsNoRestart(t *testing.T) {
	env, rt, out := liveMCPEnv(t)
	ctx := context.Background()
	url := fakeBillyURL(t)

	if code := runSet(ctx, env, []string{"mcp", "add", "http", "billy", url}); code != 0 {
		t.Fatalf("add exit %d: %s", code, out)
	}
	if strings.Contains(out.String(), "restart") {
		t.Fatalf("a live add asks for a restart: %s", out)
	}
	if st := rt.Status(ctx, "billy"); st.State != "connected" || st.Tools != 3 {
		t.Fatalf("the live runtime does not know the server: %+v", st)
	}
	out.Reset()
	if code := runMCP(ctx, env, []string{"tools", "billy"}); code != 0 {
		t.Fatalf("/mcp tools exit %d: %s", code, out)
	}
	if strings.Contains(out.String(), "not configured") || !strings.Contains(out.String(), "count_items") {
		t.Fatalf("/mcp tools after the add: %s", out)
	}

	// A removed server is gone from the runtime too.
	out.Reset()
	if code := runSet(ctx, env, []string{"mcp", "remove", "billy"}); code != 0 {
		t.Fatalf("remove exit %d: %s", code, out)
	}
	if st := rt.Status(ctx, "billy"); st.State != "not connected" {
		t.Fatalf("a removed server is still live: %+v", st)
	}
}

// TestSetMCPAddWithoutALiveRuntimeSaysRestart: with no runtime to take the
// server, the add says a restart is required instead of leaving the user to
// meet "server is not configured" later.
func TestSetMCPAddWithoutALiveRuntimeSaysRestart(t *testing.T) {
	env, _ := mcpSetEnv(t)
	var out strings.Builder
	env.Out = &out
	env.Err = &out
	if code := runSet(context.Background(), env, []string{"mcp", "add", "http", "billy", "http://127.0.0.1:8080/mcp"}); code != 0 {
		t.Fatalf("add exit %d: %s", code, out.String())
	}
	if !strings.Contains(out.String(), "restart required") {
		t.Fatalf("the add output does not say a restart is required: %s", out.String())
	}
}
