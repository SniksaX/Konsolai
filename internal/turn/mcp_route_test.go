package turn

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
)

const routerSaysAnswer = `{"intent":"answer","language":"en","reason":"question","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`

func routedTurn(t *testing.T, r *Runner, text string) Result {
	t.Helper()
	return r.RunTurn(context.Background(), Request{Text: text, Yes: true, Cwd: t.TempDir(), New: true})
}

// TestDataQuestionNamingAServerReachesATool: the router calls the question an
// answer (no tools), but it names an enabled MCP server, so the turn runs as a
// lookup, the read-only tools are offered and a call reaches the server.
func TestDataQuestionNamingAServerReachesATool(t *testing.T) {
	billy := newFakeBilly(t)
	p := &mcpProvider{script: []llm.Message{
		{Role: llm.RoleAssistant, Content: routerSaysAnswer},
		matrixCall("c1", "billy__count_items", `{"period":"month"}`),
		finishCall("2026-01: 12 items; 2026-02: 9 items"),
	}}
	r := billyRunner(t, p, billy, config.MCPTrustAsk, "*")
	res := routedTurn(t, r, "How many items per month do we have? in billy")
	if res.ExitCode != 0 || res.Intent != "lookup" {
		t.Fatalf("exit %d intent %q reason %q", res.ExitCode, res.Intent, res.Reason)
	}
	if calls := billy.Calls(); len(calls) != 1 || calls[0] != "count_items" {
		t.Fatalf("calls that reached the server: %v", calls)
	}
	reqs := p.requests()
	if len(reqs) != 3 {
		t.Fatalf("%d model requests, want router + 2 lookup steps", len(reqs))
	}
	for _, name := range []string{"billy__count_items", "billy__list_items", "billy__create_item"} {
		if !hasTool(reqs[1].toolNames(), name) {
			t.Fatalf("the lookup turn does not offer %s: %v", name, reqs[1].toolNames())
		}
	}
	if got := reqs[2].lastToolResult(); !strings.Contains(got, "12 items") {
		t.Fatalf("the tool result did not reach the model: %q", got)
	}
}

// TestDataQuestionMatchingToolDescriptionsReachesATool: without the server's
// name, a question that matches the cached tool descriptions is routed the same
// way, and a question that matches nothing stays an answer.
func TestDataQuestionMatchingToolDescriptionsReachesATool(t *testing.T) {
	billy := newFakeBilly(t)
	p := &mcpProvider{script: []llm.Message{
		{Role: llm.RoleAssistant, Content: routerSaysAnswer},
		matrixCall("c1", "billy__count_items", `{}`),
		finishCall("done"),
	}}
	r := billyRunner(t, p, billy, config.MCPTrustAsk, "*")
	// An earlier /mcp tools or /set mcp add leaves the catalog cached.
	if _, err := r.MCPRuntime.LiveManager().Tools(context.Background(), "billy"); err != nil {
		t.Fatal(err)
	}
	res := routedTurn(t, r, "How many items per month do we have?")
	if res.Intent != "lookup" || len(billy.Calls()) != 1 {
		t.Fatalf("intent %q calls %v", res.Intent, billy.Calls())
	}

	// A question about something else stays an answer with no MCP tool.
	other := &mcpProvider{script: []llm.Message{
		{Role: llm.RoleAssistant, Content: routerSaysAnswer},
		{Role: llm.RoleAssistant, Content: "A monad is a design pattern."},
	}}
	r2 := billyRunner(t, other, newFakeBilly(t), config.MCPTrustAsk, "*")
	if _, err := r2.MCPRuntime.LiveManager().Tools(context.Background(), "billy"); err != nil {
		t.Fatal(err)
	}
	res = routedTurn(t, r2, "What is a monad?")
	if res.Intent != "answer" {
		t.Fatalf("an unrelated question was raised to %q", res.Intent)
	}
}
