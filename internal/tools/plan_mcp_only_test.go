package tools

import (
	"strings"
	"testing"
)

// TestProposePlanAcceptsAnMCPOnlyPlan: a plan whose actions are only MCP tool
// calls needs no command lines and no files.
func TestProposePlanAcceptsAnMCPOnlyPlan(t *testing.T) {
	tool := newProposePlan(false, "how many items per month in billy")
	for name, raw := range map[string]string{
		"read call": `{"summary":"Count items per month on billy","steps":["call billy__count_items"],"tools":["billy__count_items"]}`,
		// "Create ... 2026.02" looks like a file edit to the prose heuristic.
		"write call": `{"summary":"Create an item in 2026.02","steps":["call billy:create_item for 2026.02"],"tools":["billy:create_item"]}`,
	} {
		act, err := tool.Prepare(raw)
		if err != nil {
			t.Fatalf("%s: an MCP-only plan was rejected: %v", name, err)
		}
		declared, ok := act.(interface{ PlanTools() []string })
		if !ok || len(declared.PlanTools()) != 1 {
			t.Fatalf("%s: the plan lost its tools", name)
		}
	}
}

// TestProposePlanStillNeedsActionsOrTools: a plan with no commands, no files and
// no MCP tools is rejected as before, and the message does not suggest tools to
// a plan that declared some.
func TestProposePlanStillNeedsActionsOrTools(t *testing.T) {
	tool := newProposePlan(false, "do it")
	_, err := tool.Prepare(`{"summary":"s","steps":["Review the situation and report back to the user"]}`)
	if err == nil || !strings.Contains(err.Error(), "list the exact command lines") {
		t.Fatalf("a plan with no action: %v", err)
	}
	// Tools do not excuse a plan that also writes a file without naming it.
	_, err = tool.Prepare(`{"summary":"s","steps":["write main.go"],"commands":["touch main.go"],"tools":["billy__count_items"]}`)
	if err == nil || !strings.Contains(err.Error(), "files is required") {
		t.Fatalf("a file write with tools but no files: %v", err)
	}
}
