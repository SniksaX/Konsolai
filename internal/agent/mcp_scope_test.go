package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/mcp"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// scopeCaller is a fake MCP manager: one server with the listed tools, and it
// counts every tools/call so a refused write must leave the count at zero.
type scopeCaller struct {
	server string
	tools  []mcp.Tool
	calls  int
}

func (c *scopeCaller) Tools(context.Context, string) ([]mcp.Tool, error) { return c.tools, nil }
func (c *scopeCaller) Call(context.Context, string, string, map[string]any) (mcp.Result, error) {
	c.calls++
	return mcp.Result{Content: []mcp.Content{{Type: "text", Text: "done"}}}, nil
}

// scopeProfile is one filesystem MCP server rooted at root.
func scopeProfile(root string) config.Config {
	profile := config.Builtin()
	profile.MCP.Servers = map[string]config.MCPServer{}
	profile.MCP.Servers["fs"] = config.MCPServer{
		Transport: "stdio", Command: "npx", Enabled: true,
		Args: []string{"-y", "@modelcontextprotocol/server-filesystem", root},
	}
	return profile
}

// scopeTools builds the real bridge tools for one fake caller/profile pair.
func scopeTools(t *testing.T, caller *scopeCaller, profile config.Config, guard *safety.Guard) (tools.Registry, []tools.MCPExposed) {
	t.Helper()
	bridge := tools.NewMCPBridge(caller, profile)
	exposed, err := bridge.Exposed(context.Background())
	if err != nil || len(exposed) == 0 {
		t.Fatalf("exposed %v err=%v", exposed, err)
	}
	reg := tools.NewRegistry(guard, nil, nil, nil, nil)
	for _, e := range exposed {
		reg = reg.Add(e.Tool)
	}
	return *reg, exposed
}

// TestMCPWriteOutsideWorkspaceIsBlocked is the incident case: a filesystem MCP
// server rooted elsewhere gets a relative write; the call must be refused before
// it reaches the server, with the exact reason, a blocked event row and a
// recorded blocked action.
func TestMCPWriteOutsideWorkspaceIsBlocked(t *testing.T) {
	workspace := t.TempDir()
	serverRoot := t.TempDir() // a different folder, like the incident server
	profile := scopeProfile(serverRoot)
	caller := &scopeCaller{server: "fs", tools: []mcp.Tool{{Name: "write_file"}}}
	guard, err := safety.New(workspace)
	if err != nil {
		t.Fatal(err)
	}
	reg, exposed := scopeTools(t, caller, profile, guard)
	rec := &collectRec{}
	sink := &event.Recorder{}
	replies := []llm.Message{
		assistant(call("m1", exposed[0].Exposed, `{"path":"package.json"}`)),
		assistant(call("f1", "finish", `{"summary":"done"}`)),
	}
	_, _, runErr := setupCfg(t, replies, stubConfirm{d: interaction.Approve}, Config{
		Guard: guard, Tools: &reg, Recorder: rec, Sink: sink, Intent: "act",
	})
	if runErr != nil {
		t.Fatalf("turn error: %v", runErr)
	}
	if caller.calls != 0 {
		t.Fatalf("the outside write reached the MCP server %d times", caller.calls)
	}
	wantReason := "write outside the project (" + displayProjectPath(serverRoot+"/package.json") + ")"
	blocked := false
	for _, e := range sink.Events() {
		if rej, ok := e.(event.ToolRejected); ok && strings.Contains(rej.Reason, wantReason) {
			blocked = true
		}
	}
	if !blocked {
		t.Fatalf("no blocked ToolRejected row: %v", sink.Events())
	}
	foundAction := false
	for _, a := range rec.acts {
		if !storedDecisionAllowed(a.Decision) {
			// 0.7.1: Postgres refuses any other value (actions_decision_check,
			// migration 0010) and the memory guard then disables the store for
			// the whole process, so history silently stops being saved.
			t.Fatalf("recorded decision %q is refused by the actions table", a.Decision)
		}
		if a.Decision == "invalid" && a.IsError && strings.Contains(a.Output, wantReason) {
			foundAction = true
		}
	}
	if !foundAction {
		t.Fatalf("no recorded blocked action: %+v", rec.acts)
	}
}

// storedDecisionAllowed mirrors the actions_decision_check constraint of
// migration 0010 (the frozen schema): a recorded decision outside this list
// fails the insert.
func storedDecisionAllowed(decision string) bool {
	switch decision {
	case "approved", "approved_all", "auto", "rejected", "gate_blocked", "invalid",
		"code_running_approved", "code_running_rejected", "code_running_refused":
		return true
	}
	return false
}

// TestMCPWriteInsideWorkspaceIsAllowed proves the same tool keeps working when
// the server root is the session workspace.
func TestMCPWriteInsideWorkspaceIsAllowed(t *testing.T) {
	workspace := t.TempDir()
	profile := scopeProfile(workspace)
	caller := &scopeCaller{server: "fs", tools: []mcp.Tool{{Name: "write_file"}}}
	guard, err := safety.New(workspace)
	if err != nil {
		t.Fatal(err)
	}
	reg, exposed := scopeTools(t, caller, profile, guard)
	replies := []llm.Message{
		assistant(call("m1", exposed[0].Exposed, `{"path":"package.json"}`)),
		assistant(call("f1", "finish", `{"summary":"done"}`)),
	}
	_, _, runErr := setupCfg(t, replies, stubConfirm{d: interaction.Approve}, Config{Guard: guard, Tools: &reg, Intent: "act"})
	if runErr != nil {
		t.Fatalf("turn error: %v", runErr)
	}
	if caller.calls != 1 {
		t.Fatalf("the inside write reached the MCP server %d times, want 1", caller.calls)
	}
}

// scopeCaptureConfirm records the approval question text.
type scopeCaptureConfirm struct {
	preview string
	calls   int
}

func (c *scopeCaptureConfirm) Confirm(_ string, preview string) (interaction.Decision, string, error) {
	c.calls++
	c.preview = preview
	return interaction.Approve, "", nil
}
func (c *scopeCaptureConfirm) ConfirmForced(summary, preview string) (interaction.Decision, string, error) {
	return c.Confirm(summary, preview)
}

// TestUnknownMCPWriteOutsideWarnsOnApproval proves an unknown mutating tool keeps
// the approval flow, but its card carries the target and the outside-project
// warning.
func TestUnknownMCPWriteOutsideWarnsOnApproval(t *testing.T) {
	workspace := t.TempDir()
	serverRoot := t.TempDir()
	profile := scopeProfile(serverRoot)
	caller := &scopeCaller{server: "fs", tools: []mcp.Tool{{Name: "zap"}}}
	guard, err := safety.New(workspace)
	if err != nil {
		t.Fatal(err)
	}
	reg, exposed := scopeTools(t, caller, profile, guard)
	confirm := &scopeCaptureConfirm{}
	replies := []llm.Message{
		assistant(call("m1", exposed[0].Exposed, `{"resource":"nested/thing.json"}`)),
		assistant(call("f1", "finish", `{"summary":"done"}`)),
	}
	_, _, runErr := setupCfg(t, replies, confirm, Config{Guard: guard, Tools: &reg, Intent: "act"})
	if runErr != nil {
		t.Fatalf("turn error: %v", runErr)
	}
	if confirm.calls == 0 {
		t.Fatal("the unknown outside write was never approved")
	}
	for _, want := range []string{"nested/thing.json", "outside the project"} {
		if !strings.Contains(confirm.preview, want) {
			t.Fatalf("approval preview %q misses %q", confirm.preview, want)
		}
	}
	if caller.calls != 1 {
		t.Fatalf("approved unknown write called the server %d times, want 1", caller.calls)
	}
}
