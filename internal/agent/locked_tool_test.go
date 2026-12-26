package agent

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestLockedToolGetsThePlanGateMessage pins WEB-20 B5: a run_shell call before
// the plan (DeepSeek used the wrong argument name too) must answer with the plan
// gate message, not a Go JSON decoder error.
func TestLockedToolGetsThePlanGateMessage(t *testing.T) {
	_, rep, err := setupCfg(t, []llm.Message{
		assistant(call("1", "run_shell", `{"command":"go build ./..."}`)),
		assistant(call("2", "propose_plan", `{"summary":"build","steps":["build"],"files":[],"commands":["go build ./..."]}`)),
		assistant(call("3", "run_shell", `{"cmd":"go build ./..."}`)),
		assistant(call("4", "finish", `{"summary":"built"}`)),
	}, stubConfirm{d: interaction.Approve}, Config{RequirePlan: true})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	var locked, decoded string
	for _, req := range rep.reqs {
		for _, msg := range req {
			if msg.Role != llm.RoleTool {
				continue
			}
			if strings.Contains(msg.Content, "run_shell is locked until a plan is approved; call propose_plan") {
				locked = msg.Content
			}
			if strings.Contains(msg.Content, "json:") || strings.Contains(msg.Content, "tools: decode") {
				decoded = msg.Content
			}
		}
	}
	if locked == "" {
		t.Fatalf("the locked run_shell call did not get the plan gate message: %+v", rep.reqs)
	}
	if decoded != "" {
		t.Fatalf("a Go decoder error reached the model: %q", decoded)
	}
	// The same tool with our schema argument name runs after the approved plan.
	got := rep.lastTool()
	if got.Role != llm.RoleTool || strings.Contains(got.Content, "error") {
		t.Fatalf("run_shell after the plan did not run: %q", got.Content)
	}
}

// TestOfferedToolInvalidArgumentsAreWordedForTheModel pins the second half of
// B5: a decoder failure on an OFFERED tool is a short model-facing message, not
// Go internals.
func TestOfferedToolInvalidArgumentsAreWordedForTheModel(t *testing.T) {
	_, rep, err := setupCfg(t, []llm.Message{
		assistant(call("1", "read_file", `{"wrong_field":true}`)),
		assistant(call("2", "finish", `{"summary":"done"}`)),
	}, nil, Config{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	var rejected string
	for _, req := range rep.reqs {
		for _, msg := range req {
			if msg.Role == llm.RoleTool && strings.Contains(msg.Content, `read_file has no argument "wrong_field"; it takes `) {
				rejected = msg.Content
			}
			if msg.Role == llm.RoleTool && (strings.Contains(msg.Content, "json:") || strings.Contains(msg.Content, "tools: decode")) {
				t.Fatalf("Go decoder internals reached the model: %q", msg.Content)
			}
		}
	}
	if rejected == "" {
		t.Fatalf("no model-facing invalid-arguments message: %+v", rep.reqs)
	}
}
