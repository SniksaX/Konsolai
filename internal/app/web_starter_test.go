package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/mcp"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// webStarterAnswerDecision is the scripted router reply for a plain answer
// turn; the web starter test never reaches a model call (the context is
// cancelled first), the decision only keeps the fixture honest.
const webStarterAnswerDecision = `{"intent":"answer","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`

// webStarterFixture is the option set the web entry point passes: the same
// profile/client/memory/runtime/MCP pieces the terminal runner gets.
type webStarterFixture struct {
	o      WebStarterOptions
	client *llm.Client
	fast   *llm.Client
	prof   config.Profile
}

// newWebStarterFixture builds the runner inputs without touching the user's
// config, database or MCP servers: the config service reads a throwaway file
// and the MCP runtime is a bare value the starter only has to attach.
func newWebStarterFixture(t *testing.T) webStarterFixture {
	t.Helper()
	client, _, endpoint := testsupport.NewProvider(t, webStarterAnswerDecision, testsupport.ContentMessage("hello"))
	fast, _, fastEndpoint := testsupport.NewProvider(t, webStarterAnswerDecision, testsupport.ContentMessage("fast hello"))
	prof := config.Builtin()
	prof.Name = "web-parity"
	prof.SetMain(endpoint, "test", false)
	prof.SetFast("fast", fastEndpoint, "fast-test", false)
	prof.Database.URL = ""
	prof.RAG.Enabled = false

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("defaults: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := configsvc.New(configsvc.Options{Path: path})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}

	return webStarterFixture{
		o: WebStarterOptions{
			Profile:    prof,
			Config:     svc,
			Client:     client,
			FastClient: fast,
			Mem:        memory.NewGuard(nil, nil),
			Runtime:    corestate.New(corestate.Options{}),
			Version:    "v-parity",
			CWD:        dir,
			MCPRuntime: &turn.MCPRuntime{},
		},
		client: client,
		fast:   fast,
		prof:   prof,
	}
}

// TestWebStarterRunnerMatchesTheOptions pins the parity contract: the one
// shared runner must carry every core field the terminal builds, including the
// MCP runtime the page needs (otherwise a private MCP server never reaches the
// page as a question).
func TestWebStarterRunnerMatchesTheOptions(t *testing.T) {
	t.Cleanup(func() { config.SetRuntime(nil) })
	f := newWebStarterFixture(t)

	runner := newWebRunner(f.o)

	if runner.Profile.Name != f.prof.Name {
		t.Fatalf("runner profile %q, want %q", runner.Profile.Name, f.prof.Name)
	}
	if runner.Config != f.o.Config {
		t.Fatal("runner config service is not the one the entry passes")
	}
	if runner.Client != f.client || runner.FastClient != f.fast {
		t.Fatal("runner clients are not the ones the entry passes")
	}
	if runner.Mem != f.o.Mem {
		t.Fatal("runner memory guard is not the one the entry passes")
	}
	if runner.Runtime != f.o.Runtime {
		t.Fatal("runner corestate runtime is not the one the entry passes")
	}
	if runner.Version != "v-parity" {
		t.Fatalf("runner version %q", runner.Version)
	}
	if runner.MCPRuntime != f.o.MCPRuntime {
		t.Fatal("runner MCP runtime is not attached")
	}
	if runner.MCPPrivateConfirm == nil {
		t.Fatal("runner MCP private-server hook is nil; a private server would be silently refused")
	}
	if got := config.Runtime(); got != f.o.Runtime {
		t.Fatal("the config remote gate did not get the web runtime")
	}
}

// TestWebStarterInstallsPerTurnSinkAndQuestions covers the per-turn wiring the
// page depends on: every turn runs on its own runner, that runner gets the
// turn's sink and a confirmer that asks the turn's page interactor, and the MCP
// private-server hook is rebound to the same interactor. The factory runner the
// entry keeps carries no per-turn state.
func TestWebStarterInstallsPerTurnSinkAndQuestions(t *testing.T) {
	t.Cleanup(func() { config.SetRuntime(nil) })
	f := newWebStarterFixture(t)
	var runnersMu sync.Mutex
	var runners []*turn.Runner
	f.o.TurnRunner = func(runner *turn.Runner) {
		runnersMu.Lock()
		runners = append(runners, runner)
		runnersMu.Unlock()
	}

	factory, start := newWebStarter(f.o)
	if factory.Sink != nil || factory.OpenConfirm != nil {
		t.Fatal("per-turn hooks were installed on the factory runner")
	}

	// The factory's static MCP hook must refuse (no page interactor yet) rather
	// than allow a private server by default.
	if ok, err := factory.MCPPrivateConfirm("private-srv"); ok || err != nil {
		t.Fatalf("MCP private hook before a turn: %v %v", ok, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the turn fails fast; only the per-turn installation is under test
	sink := &testsupport.RecordingSink{}
	ask := testsupport.NewScriptedInteractor(
		interaction.Answer{Choice: interaction.ChoiceApprove},
		interaction.Answer{Choice: interaction.ChoiceApprove},
		interaction.Answer{Choice: interaction.ChoiceYes},
	)
	start(ctx, web.TurnRequest{Text: "hello"}, sink, ask)

	runnersMu.Lock()
	got := append([]*turn.Runner(nil), runners...)
	runnersMu.Unlock()
	if len(got) != 1 {
		t.Fatalf("%d per-turn runners, want 1", len(got))
	}
	runner := got[0]
	if runner == factory {
		t.Fatal("the turn reused the factory runner instead of a private one")
	}
	if runner.Sink != sink {
		t.Fatal("the turn sink was not installed on the per-turn runner")
	}
	if runner.OpenConfirm == nil {
		t.Fatal("the turn confirmer was not installed on the per-turn runner")
	}
	var started, ended bool
	for _, ev := range sink.Snapshot() {
		switch ev.(type) {
		case event.TurnStarted:
			started = true
		case event.TurnEnded:
			ended = true
		}
	}
	if !started || !ended {
		t.Fatal("the turn sink did not receive the turn lifecycle events")
	}

	// The plan question goes through the page interactor of this turn.
	conf, closeConf, err := runner.OpenConfirm(false)
	if err != nil {
		t.Fatal(err)
	}
	defer closeConf()
	planner, hasPlan := conf.(interface {
		ConfirmPlan(summary, preview string) (interaction.Decision, string, error)
	})
	if !hasPlan {
		t.Fatalf("page confirmer does not expose the plan question: %T", conf)
	}
	decision, _, err := planner.ConfirmPlan("plan: test", "preview")
	if err != nil {
		t.Fatal(err)
	}
	if decision != interaction.Approve {
		t.Fatalf("page confirmer decision %v, want approve", decision)
	}
	actionDecision, _, err := conf.Confirm("write_file package.json", "new file")
	if err != nil || actionDecision != interaction.Approve {
		t.Fatalf("per-action confirm %v %v", actionDecision, err)
	}

	// The MCP private-server question reaches the same interactor as the
	// neutral mcp_private question. This turn is stopped, so its yes is none.
	ok, err := runner.MCPPrivateConfirm("private-srv")
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("MCP private hook of a stopped turn: %v %v", ok, err)
	}
	asked := ask.Questions()
	if len(asked) != 3 {
		t.Fatalf("page questions %v", asked)
	}
	if asked[0].Kind != interaction.PlanApproval {
		t.Fatalf("first question kind %v", asked[0].Kind)
	}
	if asked[1].Kind != interaction.ConfirmAction || asked[1].Title != "write_file package.json" {
		t.Fatalf("per-action question %+v", asked[1])
	}
	if asked[2].Kind != interaction.MCPPrivate || asked[2].Subject() != "private-srv" {
		t.Fatalf("MCP private question %+v", asked[2])
	}
}

// TestMCPPrivatePromptAsksThePage pins the adapter: a nil interactor refuses
// without asking and a page answer maps yes/no to allow/refuse.
func TestMCPPrivatePromptAsksThePage(t *testing.T) {
	ok, err := MCPPrivatePrompt(context.Background, nil)("private-srv")
	if ok || err != nil {
		t.Fatalf("nil interactor: %v %v", ok, err)
	}
	for _, tc := range []struct {
		choice interaction.Choice
		want   bool
	}{
		{interaction.ChoiceYes, true},
		{interaction.ChoiceNo, false},
	} {
		ask := testsupport.NewScriptedInteractor(interaction.Answer{Choice: tc.choice})
		ok, err := MCPPrivatePrompt(context.Background, ask)("private-srv")
		if err != nil {
			t.Fatal(err)
		}
		if ok != tc.want {
			t.Fatalf("choice %v mapped to %v", tc.choice, ok)
		}
		asked := ask.Questions()
		if len(asked) != 1 || asked[0].Kind != interaction.MCPPrivate || asked[0].Subject() != "private-srv" {
			t.Fatalf("question %+v", asked)
		}
	}
}

// webStarterLookupDecision is the scripted router reply for a lookup turn. The
// behavioural MCP test forces the intent anyway; the fixture only needs a live
// lookup path.
const webStarterLookupDecision = `{"intent":"lookup","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`

// webStarterMCPCaller is the fake MCP bridge behind the private server; it
// records that the server was only listed after the page allowed it.
type webStarterMCPCaller struct{ lists int }

func (c *webStarterMCPCaller) Tools(context.Context, string) ([]mcp.Tool, error) {
	c.lists++
	return []mcp.Tool{{Name: "echo", Description: "echo the input", ReadOnly: true}}, nil
}

func (c *webStarterMCPCaller) Call(context.Context, string, string, map[string]any) (mcp.Result, error) {
	return mcp.Result{}, nil
}

// TestWebStarterAsksThePageForAPrivateMCPServer is the behavioural side of the
// parity fix: on a real turn through the starter a private server behind a
// remote main model is offered only after the page answers the mcp_private
// question. Without the runtime and hook wiring the private server is never
// offered and the page is never asked.
func TestWebStarterAsksThePageForAPrivateMCPServer(t *testing.T) {
	t.Cleanup(func() { config.SetRuntime(nil) })
	client, _, _ := testsupport.NewProvider(t, webStarterLookupDecision, testsupport.ContentMessage("looked up"))
	prof := config.Builtin()
	prof.Name = "web-mcp"
	// The configured main model is remote (the client dials the local scripted
	// provider); that is what makes a private MCP server need a confirmation.
	prof.SetMain("http://203.0.113.9/v1", "remote-main", false)
	prof.Database.URL = ""
	prof.RAG.Enabled = false
	private := config.DefaultMCPServer()
	private.Transport = "stdio"
	private.Command = "true"
	private.Private = true
	prof.MCP.Servers = map[string]config.MCPServer{"private-srv": private}

	caller := &webStarterMCPCaller{}
	mcpRT := &turn.MCPRuntime{Profile: prof, Bridge: tools.NewMCPBridge(caller, prof), MaxInline: 15}
	_, start := newWebStarter(WebStarterOptions{
		Profile: prof, Client: client, Mem: memory.NewGuard(nil, nil),
		Runtime: corestate.New(corestate.Options{
			// The remote gate itself is answered by the process, so this test
			// isolates the private-server question the page must answer.
			RemotePrompt:      func(string) (bool, error) { return true, nil },
			RemoteInteractive: func() bool { return true },
		}),
		MCPRuntime: mcpRT, Version: "v-parity", CWD: t.TempDir(),
	})
	ask := testsupport.NewScriptedInteractor(interaction.Answer{Choice: interaction.ChoiceYes})
	res := start(context.Background(), web.TurnRequest{Text: "look up the docs", Intent: "lookup"}, &testsupport.RecordingSink{}, ask)
	if res.ExitCode != 0 {
		t.Fatalf("lookup turn exit %d", res.ExitCode)
	}
	asked := ask.Questions()
	if len(asked) != 1 {
		t.Fatalf("page questions %v, want one mcp_private question", asked)
	}
	if asked[0].Kind != interaction.MCPPrivate || asked[0].Subject() != "private-srv" {
		t.Fatalf("question %+v, want mcp_private about private-srv", asked[0])
	}
	if caller.lists == 0 {
		t.Fatal("the private server was never listed after the page allowed it")
	}
}

// The page's choice for the session wins over agents.mode.
func TestWebStarterSubAgentsOfTheTurn(t *testing.T) {
	t.Cleanup(func() { config.SetRuntime(nil) })
	for choice, want := range map[string]bool{"": false, "on": true, "auto": false} {
		client, model, endpoint := testsupport.NewProvider(t, webStarterLookupDecision, testsupport.FinishCall())
		client.PinContext(32768)
		prof := config.Builtin()
		prof.SetMain(endpoint, "test", false)
		prof.Agents.Mode = config.AgentsOff
		_, start := newWebStarter(WebStarterOptions{Profile: prof, Client: client, Mem: memory.NewGuard(nil, nil),
			Runtime: corestate.New(corestate.Options{}), CWD: t.TempDir()})
		start(context.Background(), web.TurnRequest{Text: "look around", Intent: "lookup", SubAgents: choice}, &testsupport.RecordingSink{}, testsupport.NewScriptedInteractor())
		calls := model.ChatRequests()
		if len(calls) == 0 || strings.Contains(calls[len(calls)-1][0].Content, scout.UseRule) != want {
			t.Errorf("choice %q: offered is not %v (%d calls)", choice, want, len(calls))
		}
	}
}

// TestEveryQuestionGoesToTheChatOfItsTurn runs the questions of three turns at
// the same time: plan, files, network, app, keep and the others.
func TestEveryQuestionGoesToTheChatOfItsTurn(t *testing.T) {
	t.Cleanup(func() { config.SetRuntime(nil) })
	f := newWebStarterFixture(t)
	f.o.Runtime = corestate.New(corestate.Options{PerChat: true, RemoteInteractive: func() bool { return true }})
	var mu sync.Mutex
	runners := map[event.Sink]*turn.Runner{}
	f.o.TurnRunner = func(r *turn.Runner) {
		mu.Lock()
		runners[r.Sink] = r
		mu.Unlock()
	}
	_, start := newWebStarter(f.o)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var wg sync.WaitGroup
	for _, chat := range []string{"alpha", "bravo", "charlie"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sink := &testsupport.RecordingSink{}
			ask := testsupport.NewScriptedInteractor()
			start(ctx, web.TurnRequest{Text: "hello " + chat}, sink, ask)
			mu.Lock()
			runner := runners[sink]
			mu.Unlock()
			conf, done, err := runner.OpenConfirm(false)
			if err != nil {
				t.Error(err)
				return
			}
			defer done()
			w := conf.(webConfirmer)
			before := len(ask.Questions())
			w.ConfirmPlan(chat, "")
			w.Confirm(chat, "")
			w.ConfirmForced(chat, "")
			w.ConfirmSensitive(chat, "")
			w.ConfirmRunWritten(chat, "")
			w.AskClarification(chat, []string{"one", "two"})
			w.ConfirmServiceHint(chat, "")
			w.WatchCheck(ctx, chat)
			for _, kind := range []interaction.Kind{interaction.ShowPlan, interaction.HostCommand, interaction.StartApp, interaction.KeepFiles, interaction.RemoteConfirm} {
				w.AskQuestion(ctx, interaction.Question{Kind: kind, Title: chat})
			}
			runner.AskRemote(ctx, interaction.Question{Kind: interaction.RemoteConfirm, Title: chat})
			runner.MCPPrivateConfirm(chat)
			asked := ask.Questions()[before:]
			if len(asked) != 15 {
				t.Errorf("%s got %d questions, want 15", chat, len(asked))
			}
			for _, q := range asked {
				if !strings.Contains(q.Title+q.Detail, chat) {
					t.Errorf("%s got the question of another chat: %+v", chat, q)
				}
			}
		}()
	}
	wg.Wait()
}
