package agent

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// mcpBackedFake is the bridge-shaped fake tool marked as an MCP tool, the way
// the real bridge's tools are.
type mcpBackedFake struct{ mcpMutableTool }

func (mcpBackedFake) MCPBacked() bool { return true }

const mcpOnlyPlan = `{"summary":"Count the items per month","steps":["call fake:tool"],"tools":["fake:tool"]}`

func runPlanLoop(t *testing.T, root string, replies []llm.Message, conf *countingConfirm) (*replay, string) {
	t.Helper()
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	client, rep := newReplay(t, replies)
	reg := tools.NewRegistry(g, io.Discard, nil, nil, nil).Add(mcpBackedFake{})
	var out strings.Builder
	if err := testRun(context.Background(), Config{
		Client: client, Tools: reg, Confirmer: conf, Out: &out, Err: io.Discard,
		RequirePlan: true, MaxSteps: 16, Intent: "act",
	}, "sys", "how many items per month in fake"); err != nil {
		t.Fatalf("run: %v", err)
	}
	return rep, out.String()
}

// TestSecondPlanAfterApprovalIsRejected: once a plan is approved, another
// propose_plan in the same turn is answered "plan already approved, execute it"
// without a second confirmation, and the next step still offers the MCP tool.
func TestSecondPlanAfterApprovalIsRejected(t *testing.T) {
	conf := &countingConfirm{d: interaction.Approve}
	rep, _ := runPlanLoop(t, t.TempDir(), []llm.Message{
		assistant(call("1", "propose_plan", mcpOnlyPlan)),
		assistant(call("2", "propose_plan", mcpOnlyPlan)),
		assistant(call("3", "mcp_mut", `{}`)),
		assistant(call("4", "finish", `{"summary":"done"}`)),
	}, conf)
	if got := rep.toolContent("2"); !strings.Contains(got, "plan already approved, execute it") {
		t.Fatalf("the second plan got %q", got)
	}
	if conf.calls != 1 {
		t.Fatalf("%d confirmations, want only the first plan's", conf.calls)
	}
	if got := rep.toolContent("3"); !strings.Contains(got, "mcp result") {
		t.Fatalf("the MCP call did not run after the rejected plan: %q", got)
	}
	// The step after the approval offers the MCP tool.
	if !hasSpec(rep.tools[1], "mcp_mut") {
		t.Fatal("the executing step does not offer the MCP tool")
	}
}

// TestForcedExecutionStepKeepsTheMCPTools: after six read-only steps with an
// approved plan the agent narrows the next step to the changing tools; an MCP
// tool is one of them.
func TestForcedExecutionStepKeepsTheMCPTools(t *testing.T) {
	root := t.TempDir()
	var replies []llm.Message
	replies = append(replies, assistant(call("p", "propose_plan", mcpOnlyPlan)))
	for i, dir := range []string{"a", "b", "c", "d", "e", "f"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		replies = append(replies, assistant(call("r"+string(rune('0'+i)), "list_dir", `{"path":"`+dir+`"}`)))
	}
	replies = append(replies,
		assistant(call("m", "mcp_mut", `{}`)),
		assistant(call("fin", "finish", `{"summary":"done"}`)),
	)
	conf := &countingConfirm{d: interaction.Approve}
	rep, _ := runPlanLoop(t, root, replies, conf)
	forced := -1
	for i, specs := range rep.tools {
		if !hasSpec(specs, "list_dir") && hasSpec(specs, "run_shell") && i > 0 {
			forced = i
			break
		}
	}
	if forced < 0 {
		t.Fatalf("no request narrowed to the changing tools; offered per request: %v", offeredNames(rep))
	}
	if !hasSpec(rep.tools[forced], "mcp_mut") {
		t.Fatalf("the forced execution step dropped the MCP tool: %v", offeredNames(rep)[forced])
	}
}

func offeredNames(rep *replay) [][]string {
	out := make([][]string, 0, len(rep.tools))
	for _, specs := range rep.tools {
		var names []string
		for _, s := range specs {
			names = append(names, s.Function.Name)
		}
		out = append(out, names)
	}
	return out
}
