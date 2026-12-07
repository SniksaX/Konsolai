package turn

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestFindToolLeavesTheToolsArrayAfterItsCap: two servers above the inline cap,
// so the catalog sits behind mcp_find_tool. After its third search the tool is
// gone from the tools array, and a model that keeps calling it is stopped after
// three steps with no new tool result, with one plain line.
func TestFindToolLeavesTheToolsArrayAfterItsCap(t *testing.T) {
	plan := `{"summary":"Look up the schema","steps":["call billy__analytics_schema"],"tools":["billy__analytics_schema"]}`
	script := []llm.Message{matrixCall("p1", "propose_plan", plan)}
	for i, q := range []string{"schema", "query", "export"} {
		script = append(script, matrixCall(fmt.Sprintf("f%d", i), "mcp_find_tool", `{"query":"`+q+`"}`))
	}
	for i := 0; i < 8; i++ {
		script = append(script, matrixCall(fmt.Sprintf("g%d", i), "mcp_find_tool", fmt.Sprintf(`{"query":"again %d"}`, i)))
	}
	p := &mcpProvider{script: script}
	r, _, _ := twoServerRunnerN(t, p, 14)
	var errB bytes.Buffer
	r.Err = &errB
	res := r.RunTurn(context.Background(), Request{Text: billyPrompt, Intent: "act", Yes: true, Cwd: t.TempDir(), New: true})
	reqs := p.requests()
	// Request 0 is the plan; requests 1 to 3 are the three searches.
	for i := 1; i <= 3; i++ {
		if !hasTool(reqs[i].toolNames(), "mcp_find_tool") {
			t.Fatalf("request %d lost the find tool before its cap: %v", i, reqs[i].toolNames())
		}
	}
	if len(reqs) < 5 {
		t.Fatalf("%d requests; the turn ended before the cap was used", len(reqs))
	}
	for i := 4; i < len(reqs); i++ {
		if hasTool(reqs[i].toolNames(), "mcp_find_tool") {
			t.Fatalf("request %d still offers mcp_find_tool after its cap: %v", i, reqs[i].toolNames())
		}
	}
	if res.ExitCode == 0 || !strings.Contains(errB.String(), "no new tool result") {
		t.Fatalf("exit %d, stderr %q: want the stall line", res.ExitCode, errB.String())
	}
	if len(reqs) > 4+3 {
		t.Fatalf("%d requests: the stalled turn ran on past three steps", len(reqs))
	}
	if n := strings.Count(errB.String(), "\n"); n != 1 {
		t.Fatalf("want one plain line, got %d lines: %q", n, errB.String())
	}
}

// TestLeakedToolMarkupIsNudgedOnceThenReplacedByOneLine: a model that answers
// with tool-call markup as text gets one nudge; if it does it again the answer
// is one plain line and the raw markup is never printed.
func TestLeakedToolMarkupIsNudgedOnceThenReplacedByOneLine(t *testing.T) {
	leak := "<tool_call><function=finish><parameter=summary>all done</parameter></function></tool_call>"
	p := &mcpProvider{script: []llm.Message{
		{Role: llm.RoleAssistant, Content: leak},
		{Role: llm.RoleAssistant, Content: leak},
	}}
	r, _, _ := twoServerRunner(t, p)
	var out, errB bytes.Buffer
	r.Out, r.Err = &out, &errB
	wireTestSink(r, true, false)
	res := r.RunTurn(context.Background(), Request{Text: "What is in billy?", Intent: "lookup", Yes: true, Cwd: t.TempDir(), New: true})
	reqs := p.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d model requests, want the leak and one retry", len(reqs))
	}
	if !strings.Contains(reqs[1].text(), "tool-call markup") {
		t.Fatal("the retry carries no nudge")
	}
	shown := out.String() + errB.String()
	if strings.Contains(shown, "<tool_call>") || strings.Contains(shown, "<function=") {
		t.Fatalf("raw markup was rendered:\n%s", shown)
	}
	if !strings.Contains(out.String(), "tool-call markup instead of text") {
		t.Fatalf("no plain line in the answer: %q (exit %d)", out.String(), res.ExitCode)
	}
}

// TestLeakedMarkupThenRealAnswerIsShown: after the nudge a clean answer is
// shown as is.
func TestLeakedMarkupThenRealAnswerIsShown(t *testing.T) {
	p := &mcpProvider{script: []llm.Message{
		{Role: llm.RoleAssistant, Content: "<function=finish>"},
		{Role: llm.RoleAssistant, Content: "billy holds analytics tools."},
	}}
	r, _, _ := twoServerRunner(t, p)
	var out bytes.Buffer
	r.Out = &out
	wireTestSink(r, true, false)
	res := r.RunTurn(context.Background(), Request{Text: "What is in billy?", Intent: "lookup", Yes: true, Cwd: t.TempDir(), New: true})
	if res.ExitCode != 0 || !strings.Contains(out.String(), "billy holds analytics tools.") {
		t.Fatalf("exit %d out %q", res.ExitCode, out.String())
	}
}
