package turn

import (
	"context"
	"io"
	"net/url"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// G2(a) at the real turn runner: --allow-remote is the entry's process-scoped
// consent for a non-interactive run. Without it the gate refuses BEFORE any
// model request; with it the turn proceeds; a TTY still asks explicitly; and
// the flag never answers any other question (plan/sensitive remain what they
// were).
const allowRemoteTurnDecision = `{"intent":"answer","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`

// allowRemoteTurnProfile points the main model at a REMOTE host (0.0.0.0 is
// classified remote while the scripted client still dials its local listener).
func allowRemoteTurnProfile(t *testing.T, remote bool) config.Profile {
	t.Helper()
	client, _, endpoint := testsupport.NewProvider(t, allowRemoteTurnDecision)
	_ = client
	u, err := url.Parse(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	prof := config.Builtin()
	prof.Name = "allow-remote-turn"
	prof.SetMain("http://0.0.0.0:"+u.Port()+"/v1", "remote-main", false)
	prof.Privacy.AllowRemote = remote
	prof.Database.URL = ""
	prof.RAG.Enabled = false
	prof.UI.Stats = false
	prof.UI.Badge = false
	prof.Agent.MaxSteps.Act = 4
	return prof
}

// allowRemoteRunner builds one runner over the scripted provider.
func allowRemoteRunner(t *testing.T, allowRemote bool, interactive bool, answer *bool, prompts *int) (*Runner, *testsupport.ScriptedProvider) {
	t.Helper()
	client, provider, endpoint := testsupport.NewProvider(t, allowRemoteTurnDecision, testsupport.ContentMessage("remote-ok"))
	u, err := url.Parse(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	prof := allowRemoteTurnProfile(t, true)
	prof.SetMain("http://0.0.0.0:"+u.Port()+"/v1", "remote-main", false)
	rt := corestate.New(corestate.Options{
		RemoteInteractive: func() bool { return interactive },
		RemotePrompt: func(string) (bool, error) {
			*prompts++
			return *answer, nil
		},
	})
	config.SetRuntime(rt)
	t.Cleanup(func() { config.SetRuntime(nil) })
	var errb strings.Builder
	r := &Runner{
		Profile: prof, Client: client, Mem: memory.NewGuard(nil, nil),
		Runtime: rt, AllowRemote: allowRemote, Out: io.Discard, Err: &errb,
		OpenConfirm: func(bool) (agent.Confirmer, func(), error) { return autoConfirm{}, func() {}, nil },
	}
	return r, provider
}

func TestTurnAllowRemoteNonInteractiveRefusesBeforeAnyRequest(t *testing.T) {
	answer := true
	prompts := 0
	r, provider := allowRemoteRunner(t, false, false, &answer, &prompts)
	res := r.RunTurn(context.Background(), Request{Text: "hello", Intent: "answer", New: true, Cwd: t.TempDir(), Plain: true})
	if res.ExitCode == 0 {
		t.Fatalf("a non-interactive run without --allow-remote finished the turn (exit 0)")
	}
	stderr := r.Err.(interface{ String() string }).String()
	for _, want := range []string{"--allow-remote", "this run cannot read an answer (stdin is not a terminal)"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("refusal %q misses %q", stderr, want)
		}
	}
	if provider.Calls() != 0 {
		t.Fatalf("the refused run contacted the remote provider %d times", provider.Calls())
	}
	if prompts != 0 {
		t.Fatalf("the refused run prompted %d times", prompts)
	}
}

func TestTurnAllowRemoteNonInteractiveProceeds(t *testing.T) {
	answer := false
	prompts := 0
	r, provider := allowRemoteRunner(t, true, false, &answer, &prompts)
	res := r.RunTurn(context.Background(), Request{Text: "hello", Intent: "answer", New: true, Cwd: t.TempDir(), Plain: true})
	if res.ExitCode != 0 {
		t.Fatalf("consented run exit %d: %s", res.ExitCode, r.Err.(interface{ String() string }).String())
	}
	if provider.Calls() == 0 {
		t.Fatal("the consented run never contacted the remote provider")
	}
	if prompts != 0 {
		t.Fatalf("--allow-remote asked the confirmation %d times", prompts)
	}
}

func TestTurnAllowRemoteTTYStillAsks(t *testing.T) {
	t.Run("explicit no refuses", func(t *testing.T) {
		answer := false
		prompts := 0
		r, provider := allowRemoteRunner(t, true, true, &answer, &prompts)
		res := r.RunTurn(context.Background(), Request{Text: "hello", Intent: "answer", New: true, Cwd: t.TempDir(), Plain: true})
		if res.ExitCode == 0 {
			t.Fatal("an explicit no on a TTY allowed the remote call")
		}
		if prompts != 1 {
			t.Fatalf("TTY prompt count %d, want the explicit question once", prompts)
		}
		if provider.Calls() != 0 {
			t.Fatalf("the declined run contacted the provider %d times", provider.Calls())
		}
	})
	t.Run("explicit yes proceeds", func(t *testing.T) {
		answer := true
		prompts := 0
		r, provider := allowRemoteRunner(t, true, true, &answer, &prompts)
		res := r.RunTurn(context.Background(), Request{Text: "hello", Intent: "answer", New: true, Cwd: t.TempDir(), Plain: true})
		if res.ExitCode != 0 {
			t.Fatalf("explicit yes exit %d", res.ExitCode)
		}
		if prompts != 1 || provider.Calls() == 0 {
			t.Fatalf("prompts %d calls %d", prompts, provider.Calls())
		}
	})
}

func TestTurnAllowRemoteCannotOverridePrivacy(t *testing.T) {
	client, provider, endpoint := testsupport.NewProvider(t, allowRemoteTurnDecision, testsupport.ContentMessage("remote-ok"))
	u, err := url.Parse(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	prof := allowRemoteTurnProfile(t, false) // privacy.allow_remote = false
	prof.SetMain("http://0.0.0.0:"+u.Port()+"/v1", "remote-main", false)
	rt := corestate.New(corestate.Options{RemoteInteractive: func() bool { return false }})
	config.SetRuntime(rt)
	t.Cleanup(func() { config.SetRuntime(nil) })
	var errb strings.Builder
	r := &Runner{
		Profile: prof, Client: client, Mem: memory.NewGuard(nil, nil),
		Runtime: rt, AllowRemote: true, Out: io.Discard, Err: &errb,
		OpenConfirm: func(bool) (agent.Confirmer, func(), error) { return autoConfirm{}, func() {}, nil },
	}
	res := r.RunTurn(context.Background(), Request{Text: "hello", Intent: "answer", New: true, Cwd: t.TempDir(), Plain: true})
	if res.ExitCode == 0 {
		t.Fatal("privacy.allow_remote=false with --allow-remote finished the turn")
	}
	if !strings.Contains(errb.String(), "privacy.allow_remote") {
		t.Fatalf("refusal %q", errb.String())
	}
	if provider.Calls() != 0 {
		t.Fatalf("privacy refusal contacted the provider %d times", provider.Calls())
	}
}

// allowRemoteConfirmer records the questions the core asks and declines them.
type allowRemoteConfirmer struct {
	asked int
}

func (c *allowRemoteConfirmer) Confirm(string, string) (interaction.Decision, string, error) {
	c.asked++
	return interaction.Reject, "", nil
}

func (c *allowRemoteConfirmer) ConfirmForced(string, string) (interaction.Decision, string, error) {
	c.asked++
	return interaction.Reject, "", nil
}

// TestTurnAllowRemoteAnswersNoOtherQuestion proves the flag is remote consent
// only: with it, a build turn still asks for the plan and a declined plan ends
// the turn; nothing is auto-approved.
func TestTurnAllowRemoteAnswersNoOtherQuestion(t *testing.T) {
	plan := llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{
		ID: "1", Type: "function",
		Function: llm.FunctionCall{Name: "propose_plan", Arguments: `{"summary":"x","steps":["y"],"files":["a.txt"]}`},
	}}}
	client, provider, endpoint := testsupport.NewProvider(t, `{"intent":"build","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`, plan, plan)
	u, err := url.Parse(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	prof := allowRemoteTurnProfile(t, true)
	prof.SetMain("http://0.0.0.0:"+u.Port()+"/v1", "remote-main", false)
	rt := corestate.New(corestate.Options{RemoteInteractive: func() bool { return false }})
	config.SetRuntime(rt)
	t.Cleanup(func() { config.SetRuntime(nil) })
	confirmer := &allowRemoteConfirmer{}
	var errb strings.Builder
	r := &Runner{
		Profile: prof, Client: client, Mem: memory.NewGuard(nil, nil),
		Runtime: rt, AllowRemote: true, Out: io.Discard, Err: &errb,
		OpenConfirm: func(bool) (agent.Confirmer, func(), error) { return confirmer, func() {}, nil },
	}
	res := r.RunTurn(context.Background(), Request{Text: "build it", Intent: "build", New: true, Cwd: t.TempDir(), Plain: true})
	if confirmer.asked == 0 {
		t.Fatalf("--allow-remote auto-answered the plan question: %s", errb.String())
	}
	// A rejected plan stops the turn: the agent repeats the identical plan once
	// and then exits 5 (repeated identical rejected call) or 3 when it stops at
	// the first rejection; either way the turn does not finish (0).
	if res.ExitCode == 0 {
		t.Fatalf("the declined plan finished the turn (exit 0)")
	}
	if provider.Calls() == 0 {
		t.Fatal("the consented run never contacted the provider")
	}
}
