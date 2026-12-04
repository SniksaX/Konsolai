package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/mcp"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// The WEB-33b rule: an approval whose card carries the "outside the project"
// warning must ALWAYS ask - all_safe / "Yes for all" / one-shot --yes cannot
// auto-answer it. These tests drive the real agent loop with the real
// interaction policies the terminal/one-shot (legacy approve-all) and the web
// page (all_safe) use.

// recordingTransport is the frontend side of a policy: it records the questions
// that reached it and answers them.
type recordingTransport struct {
	asked  []interaction.Question
	answer interaction.Answer
}

func (r *recordingTransport) Ask(_ context.Context, q interaction.Question) (interaction.Answer, error) {
	r.asked = append(r.asked, q)
	return r.answer, nil
}

// policyConfirmer adapts one interaction.Policy to agent.Confirmer with the
// production question kinds (ConfirmForced -> outside_plan, sensitive writes
// -> the never-auto SensitiveWrite question).
type policyConfirmer struct{ policy *interaction.Policy }

func (p policyConfirmer) Confirm(title, preview string) (interaction.Decision, string, error) {
	return p.ask(interaction.ConfirmActionQuestion(title, preview))
}
func (p policyConfirmer) ConfirmForced(title, preview string) (interaction.Decision, string, error) {
	return p.ask(interaction.OutsidePlanQuestion(title, preview))
}
func (p policyConfirmer) ConfirmSensitive(title, preview string) (interaction.Decision, string, error) {
	return p.ask(interaction.SensitiveWriteQuestion(title, preview))
}
func (p policyConfirmer) ask(q interaction.Question) (interaction.Decision, string, error) {
	ans, err := p.policy.Ask(context.Background(), q)
	if err != nil {
		return interaction.Cancelled, "", err
	}
	return ans.Decision(), "", nil
}

// outsideUnknownWriteReplies is one act turn calling an unknown mutating MCP
// tool (best-effort outside target) and then finishing.
func outsideUnknownWriteReplies(name string) []llm.Message {
	return []llm.Message{
		assistant(call("m1", name, `{"resource":"nested/thing.json"}`)),
		assistant(call("f1", "finish", `{"summary":"done"}`)),
	}
}

// scopeFixture builds a workspace, an outside-rooted fake MCP server and the
// bridge tools for the unknown mutating tool.
func scopeFixture(t *testing.T, tool string) (workspace string, caller *scopeCaller, reg *tools.Registry, exposedName string) {
	t.Helper()
	workspace = t.TempDir()
	serverRoot := t.TempDir()
	profile := scopeProfile(serverRoot)
	caller = &scopeCaller{server: "fs", tools: []mcp.Tool{{Name: tool}}}
	guard, err := safety.New(workspace)
	if err != nil {
		t.Fatal(err)
	}
	registry, exposed := scopeTools(t, caller, profile, guard)
	return workspace, caller, &registry, exposed[0].Exposed
}

// TestOutsideWarningNeverAutoApprovedInAllSafeMode is case (a): the web page's
// all_safe mode auto-answers ordinary confirmations, but the outside warning
// takes the never-auto sensitive question, so it is shown and the call waits.
func TestOutsideWarningNeverAutoApprovedInAllSafeMode(t *testing.T) {
	workspace, caller, reg, exposed := scopeFixture(t, "zap")
	transport := &recordingTransport{answer: interaction.Answer{Choice: interaction.ChoiceReject}}
	confirmer := policyConfirmer{policy: interaction.NewApprovalModePolicy(true, transport)}
	_, _, runErr := setupCfg(t, outsideUnknownWriteReplies(exposed), confirmer, Config{
		Guard: mustGuard(t, workspace), Tools: reg, Intent: "act",
	})
	if runErr != nil {
		t.Fatalf("turn error: %v", runErr)
	}
	if len(transport.asked) != 1 || transport.asked[0].Kind != interaction.SensitiveWrite {
		t.Fatalf("all_safe auto-answered the outside warning: asked %+v", transport.asked)
	}
	if !strings.Contains(transport.asked[0].Detail, "outside the project") {
		t.Fatalf("the forced question lost the warning: %q", transport.asked[0].Detail)
	}
	if caller.calls != 0 {
		t.Fatalf("the outside write ran without an explicit answer: %d calls", caller.calls)
	}
}

// TestInsideMCPWriteKeepsAllSafeAutoApproval is case (b): without the outside
// warning, all_safe keeps its normal auto-approval and the call runs.
func TestInsideMCPWriteKeepsAllSafeAutoApproval(t *testing.T) {
	workspace := t.TempDir()
	profile := scopeProfile(workspace)
	caller := &scopeCaller{server: "fs", tools: []mcp.Tool{{Name: "zap"}}}
	guard, err := safety.New(workspace)
	if err != nil {
		t.Fatal(err)
	}
	registry, exposed := scopeTools(t, caller, profile, guard)
	transport := &recordingTransport{answer: interaction.Answer{Choice: interaction.ChoiceApprove}}
	confirmer := policyConfirmer{policy: interaction.NewApprovalModePolicy(true, transport)}
	replies := []llm.Message{
		assistant(call("m1", exposed[0].Exposed, `{"resource":"nested/thing.json"}`)),
		assistant(call("f1", "finish", `{"summary":"done"}`)),
	}
	_, _, runErr := setupCfg(t, replies, confirmer, Config{Guard: guard, Tools: &registry, Intent: "act"})
	if runErr != nil {
		t.Fatalf("turn error: %v", runErr)
	}
	if len(transport.asked) != 0 {
		t.Fatalf("an inside write without a warning asked: %+v", transport.asked)
	}
	if caller.calls != 1 {
		t.Fatalf("inside write calls %d, want 1 (auto-approved)", caller.calls)
	}
}

// TestOutsideWarningNeverAutoApprovedWithYes is case (c): the terminal/one-shot
// legacy approve-all policy (the /yes and --yes predicate) also cannot answer
// the outside warning - it still reaches the frontend and an explicit question
// is required; a reject leaves the call unrun, an explicit approve runs it.
func TestOutsideWarningNeverAutoApprovedWithYes(t *testing.T) {
	workspace, caller, reg, exposed := scopeFixture(t, "zap")
	guard := mustGuard(t, workspace)
	t.Run("reject leaves the call unrun", func(t *testing.T) {
		caller.calls = 0
		transport := &recordingTransport{answer: interaction.Answer{Choice: interaction.ChoiceReject}}
		confirmer := policyConfirmer{policy: interaction.NewPolicy(func() bool { return true }, transport)}
		_, _, runErr := setupCfg(t, outsideUnknownWriteReplies(exposed), confirmer, Config{
			Guard: guard, Tools: reg, Intent: "act", AutoApprove: true,
		})
		if runErr != nil {
			t.Fatalf("turn error: %v", runErr)
		}
		if len(transport.asked) != 1 || transport.asked[0].Kind != interaction.SensitiveWrite {
			t.Fatalf("approve-all auto-answered the outside warning: asked %+v", transport.asked)
		}
		if caller.calls != 0 {
			t.Fatalf("the outside write ran with approve-all: %d calls", caller.calls)
		}
	})
	t.Run("explicit approve runs the call once", func(t *testing.T) {
		caller.calls = 0
		transport := &recordingTransport{answer: interaction.Answer{Choice: interaction.ChoiceApprove}}
		confirmer := policyConfirmer{policy: interaction.NewPolicy(func() bool { return true }, transport)}
		_, _, runErr := setupCfg(t, outsideUnknownWriteReplies(exposed), confirmer, Config{
			Guard: guard, Tools: reg, Intent: "act", AutoApprove: true,
		})
		if runErr != nil {
			t.Fatalf("turn error: %v", runErr)
		}
		if len(transport.asked) != 1 {
			t.Fatalf("explicit approve asked %d times, want once", len(transport.asked))
		}
		if caller.calls != 1 {
			t.Fatalf("explicit approve calls %d, want 1", caller.calls)
		}
	})
}

// mustGuard builds the workspace guard for the fixture.
func mustGuard(t *testing.T, workspace string) *safety.Guard {
	t.Helper()
	guard, err := safety.New(workspace)
	if err != nil {
		t.Fatal(err)
	}
	return guard
}
