package turn

import (
	"context"
	"io"
	"net/url"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// G2(b) at the real turn runner: --yes/approve-all must never allow a private
// MCP server. The runner passes "no consent" into the private-server gate and
// only the explicit confirmation hook can say yes; a nil hook (non-interactive)
// refuses. The main model is remote so the private-server rule is active.
const privateConsentDecision = `{"intent":"lookup","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`

// privateConsentRunner builds a real runner over a private MCP server.
func privateConsentRunner(t *testing.T, confirm func(string) (bool, error)) (*Runner, *countingMCP, *testsupport.ScriptedProvider) {
	t.Helper()
	client, provider, endpoint := testsupport.NewProvider(t, privateConsentDecision, testsupport.ContentMessage("looked up"))
	u, err := url.Parse(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	prof := privateProfile()
	prof.Name = "mcp-private-consent"
	// privateProfile points main at a remote host; keep the client dialling the
	// local scripted listener while the profile stays remote.
	prof.SetMain("http://203.0.113.9:"+u.Port()+"/v1", "remote-main", false)
	prof.Database.URL = ""
	prof.RAG.Enabled = false
	prof.UI.Stats = false
	prof.UI.Badge = false
	prof.Agent.MaxSteps.Lookup = 4
	caller := &countingMCP{lists: map[string]int{}}
	rt := corestate.New(corestate.Options{
		RemotePrompt:      func(string) (bool, error) { return true, nil },
		RemoteInteractive: func() bool { return true },
	})
	config.SetRuntime(rt)
	t.Cleanup(func() { config.SetRuntime(nil) })
	mcpRT := &MCPRuntime{Profile: prof, Bridge: tools.NewMCPBridge(caller, prof), MaxInline: 15}
	runner := &Runner{
		Profile: prof, Client: client, Mem: memory.NewGuard(nil, nil),
		Runtime: rt, MCPRuntime: mcpRT, MCPPrivateConfirm: confirm,
		Out: io.Discard, Err: io.Discard,
		OpenConfirm: func(bool) (agent.Confirmer, func(), error) { return autoConfirm{}, func() {}, nil },
	}
	return runner, caller, provider
}

// runPrivateConsentTurn runs one lookup turn with --yes set.
func runPrivateConsentTurn(t *testing.T, runner *Runner) Result {
	t.Helper()
	return runner.RunTurn(context.Background(), Request{
		Text: "look at the private docs", Intent: "lookup", Yes: true, New: true,
		Cwd: t.TempDir(), Plain: true,
	})
}

func TestTurnYesNeverAllowsAPrivateMCPServer(t *testing.T) {
	// No confirmation hook (the non-interactive/--yes one-shot shape): the
	// private server is refused even though req.Yes is true.
	runner, caller, _ := privateConsentRunner(t, nil)
	res := runPrivateConsentTurn(t, runner)
	if res.ExitCode != 0 {
		t.Fatalf("lookup turn exit %d", res.ExitCode)
	}
	if caller.lists["priv"] != 0 {
		t.Fatalf("--yes allowed the private server: listed %d times", caller.lists["priv"])
	}
}

func TestTurnPrivateMCPConsentAsksTheExplicitHook(t *testing.T) {
	prompts := 0
	runner, caller, _ := privateConsentRunner(t, func(server string) (bool, error) {
		prompts++
		if server != "priv" {
			t.Errorf("private-server prompt for %q, want priv", server)
		}
		return true, nil
	})
	res := runPrivateConsentTurn(t, runner)
	if res.ExitCode != 0 {
		t.Fatalf("lookup turn exit %d", res.ExitCode)
	}
	if prompts != 1 {
		t.Fatalf("explicit private-server hook asked %d times, want once", prompts)
	}
	if caller.lists["priv"] != 1 {
		t.Fatalf("explicit yes did not allow the private server: %v", caller.lists)
	}
}

func TestTurnPrivateMCPExplicitNoRefuses(t *testing.T) {
	runner, caller, _ := privateConsentRunner(t, func(string) (bool, error) { return false, nil })
	res := runPrivateConsentTurn(t, runner)
	if res.ExitCode != 0 {
		t.Fatalf("lookup turn exit %d", res.ExitCode)
	}
	if caller.lists["priv"] != 0 {
		t.Fatalf("an explicit no still listed the private server: %v", caller.lists)
	}
}
