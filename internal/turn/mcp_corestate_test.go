package turn

import (
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
)

// mcpRuntimeFor builds a runtime without servers so no manager is created.
func mcpRuntimeFor(t *testing.T, state *corestate.Runtime) *MCPRuntime {
	t.Helper()
	profile := config.Builtin()
	rt, err := NewMCPRuntime(profile, t.TempDir(), "test")
	if err != nil {
		t.Fatalf("new MCP runtime: %v", err)
	}
	if state != nil {
		rt.SetRuntime(state)
	}
	return rt
}

// TestMCPPrivateDecisionsAreRuntimeScoped pins the classification: the
// private-server confirmation is session state in corestate, so two runtimes
// never share an allow.
func TestMCPPrivateDecisionsAreRuntimeScoped(t *testing.T) {
	rt1 := corestate.New(corestate.Options{})
	rt2 := corestate.New(corestate.Options{})
	a := mcpRuntimeFor(t, rt1)
	b := mcpRuntimeFor(t, rt2)

	promptsA, promptsB := 0, 0
	if !a.privateAllowed("", "srv", true, false, func(string) (bool, error) { promptsA++; return true, nil }) {
		t.Fatal("runtime A did not allow the private server")
	}
	if promptsA != 1 {
		t.Fatalf("runtime A prompts %d", promptsA)
	}
	// Runtime B has its own decision: it must ask and then refuse.
	if b.privateAllowed("", "srv", true, false, func(string) (bool, error) { promptsB++; return false, nil }) {
		t.Fatal("runtime B allowed without its own confirmation")
	}
	if promptsB != 1 {
		t.Fatalf("runtime B prompts %d", promptsB)
	}
	if !a.PrivateConfirmed("srv") {
		t.Fatal("runtime A lost its allow")
	}
	if b.PrivateConfirmed("srv") {
		t.Fatal("runtime B shared runtime A's allow")
	}
}

// TestMCPRuntimeDefaultStateIsPerInstance pins that a runtime without the
// process corestate installed still keeps its own decisions.
func TestMCPRuntimeDefaultStateIsPerInstance(t *testing.T) {
	a := mcpRuntimeFor(t, nil)
	b := mcpRuntimeFor(t, nil)
	if !a.privateAllowed("", "srv", true, true, nil) {
		t.Fatal("--yes did not allow on A")
	}
	if !a.PrivateConfirmed("srv") {
		t.Fatal("A did not remember the allow")
	}
	if b.PrivateConfirmed("srv") {
		t.Fatal("B leaked A's default-state allow")
	}
	if b.privateAllowed("", "srv", true, false, nil) {
		t.Fatal("B allowed without a confirmation or --yes")
	}
}

// TestMCPRuntimeSetRuntimeDetaches pins the wiring API: installing a runtime
// shares its decisions, and detaching goes back to the instance's own.
func TestMCPRuntimeSetRuntimeDetaches(t *testing.T) {
	shared := corestate.New(corestate.Options{})
	rt := mcpRuntimeFor(t, shared)
	if !rt.privateAllowed("", "srv", true, true, nil) {
		t.Fatal("allow via the shared runtime failed")
	}
	if !rt.PrivateConfirmed("srv") {
		t.Fatal("the shared runtime did not remember the allow")
	}
	rt.SetRuntime(nil)
	if rt.PrivateConfirmed("srv") {
		t.Fatal("detaching kept the shared decision")
	}
	if rt.privateAllowed("", "srv", true, false, nil) {
		t.Fatal("a detached runtime allowed without a confirmation")
	}
	rt.SetRuntime(shared)
	if !rt.PrivateConfirmed("srv") {
		t.Fatal("re-installing the shared runtime lost its decision")
	}
}

// TestMCPPrivateLabelsStayAConfigSnapshot pins the other half of the
// classification: the private label and trust mode are read from the profile
// each turn, while the confirmation decision survives a profile refresh.
func TestMCPPrivateLabelsStayAConfigSnapshot(t *testing.T) {
	profile := config.Builtin()
	profile.MCP.Servers = map[string]config.MCPServer{
		"srv": {Transport: "stdio", Command: "fake", Enabled: true, Private: true, Trust: config.MCPTrustReadOnly},
	}
	rt, err := NewMCPRuntime(profile, t.TempDir(), "test")
	if err != nil {
		t.Fatalf("new MCP runtime: %v", err)
	}
	server, ok := rt.Profile.MCPServer("srv")
	if !ok || !server.Private || server.TrustMode() != config.MCPTrustReadOnly {
		t.Fatalf("profile labels %+v ok=%v", server, ok)
	}
	if !rt.privateAllowed("", "srv", true, false, func(string) (bool, error) { return true, nil }) {
		t.Fatal("an explicit confirm did not allow the private server")
	}
	// A later /set mcp re-read changes the labels but not the decision.
	refreshed := profile
	refreshed.MCP.Servers = map[string]config.MCPServer{
		"srv": {Transport: "stdio", Command: "other", Enabled: true, Private: false, Trust: config.MCPTrustAsk},
	}
	rt.UseProfile(refreshed)
	server, _ = rt.Profile.MCPServer("srv")
	if server.Private || server.TrustMode() != config.MCPTrustAsk {
		t.Fatalf("refreshed labels %+v", server)
	}
	if !rt.PrivateConfirmed("srv") {
		t.Fatal("a profile refresh cleared the runtime decision")
	}
}
