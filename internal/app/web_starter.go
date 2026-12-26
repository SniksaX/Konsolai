package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// WebStarterOptions builds the shared runner used by the local web server. It
// carries the same process pieces the terminal entry point gives its runner:
// the config snapshot service, the model clients, the memory guard, the
// corestate runtime, the process MCP runtime and the version.
type WebStarterOptions struct {
	Profile    config.Profile
	Config     *configsvc.Service
	Client     *llm.Client
	FastClient *llm.Client
	Mem        *memory.Guard
	Runtime    *corestate.Runtime
	// Sandbox is the process's sandbox engine, shared by every turn.
	Sandbox sandbox.Engine
	// Apps keeps the apps of the process, shared by every turn.
	Apps *apps.Manager
	// MCPRuntime is the process MCP runtime built with turn.NewMCPRuntime. A
	// nil runtime leaves MCP tools off this web process entirely.
	MCPRuntime *turn.MCPRuntime
	// ModelClient builds the client of one configured model from the settings
	// of the turn; fast asks for the client of the fast role. Nil serves every
	// turn with Client and FastClient, and no other model.
	ModelClient func(prof config.Profile, name string, fast bool) (*llm.Client, error)
	Version     string
	CWD         string
	// SetAsk records the page interactor of one running turn (turnID empty when
	// the turn ends), so concurrent turns never overwrite each other's
	// question hook. Two hook signatures are accepted by recordAsk: the
	// per-turn func(turnID string, ask interaction.Interactor) the web entry
	// uses, and the legacy func(interaction.Interactor) for a sequential
	// embedder. Nil disables the registration.
	SetAsk any
	// Tools overrides the per-turn tool registry. Tests inject a deterministic
	// registry (a fake tool, a panicking tool); production leaves it nil and the
	// runner builds the real registry.
	Tools *tools.Registry
	// TurnRunner observes the runner a turn is about to use (test seam: it
	// proves every turn gets private runner state and never a shared mutable
	// runner). Nil keeps production unaffected.
	TurnRunner func(*turn.Runner)
}

// newWebRunner builds the one shared runner. The remote gate's call sites live
// in the config leaf; install this web core's runtime there so the page gets
// the remote-model question instead of the headless non-interactive refusal.
// One web server is one process.
func newWebRunner(o WebStarterOptions) *turn.Runner {
	if o.Runtime != nil {
		config.SetRuntime(o.Runtime)
	}
	runner := NewRunner(RunnerOptions{
		Profile: o.Profile, Config: o.Config, Client: o.Client, FastClient: o.FastClient,
		Mem: o.Mem, Runtime: o.Runtime, Out: io.Discard, Err: io.Discard, Version: o.Version,
		MCPRuntime: o.MCPRuntime, Sandbox: o.Sandbox, Apps: o.Apps,
	})
	if o.MCPRuntime != nil {
		// No page interactor exists before a turn starts, so a private server is
		// refused rather than allowed silently. Every turn rebinds the hook to
		// that turn's page interactor below.
		runner.MCPPrivateConfirm = MCPPrivatePrompt(nil)
	}
	if o.Tools != nil {
		runner.Tools = o.Tools
	}
	return runner
}

// newWebStarter builds the factory runner (the process wiring every turn
// copies) and the function web.Options.StartTurn wants. Each turn runs on its
// OWN runner: a fresh runner carries the per-turn sink, interactor, confirmer,
// model choice and continuity state, so two concurrent turns never share
// mutable runner state. The llm clients, corestate runtime, session service and
// MCP runtime stay shared, exactly the process pieces that are safe to share.
func newWebStarter(o WebStarterOptions) (*turn.Runner, web.StartTurn) {
	base := newWebRunner(o)
	start := func(ctx context.Context, req web.TurnRequest, sink event.Sink, ask interaction.Interactor) turn.Result {
		runner := newWebRunner(o)
		// The turn gets a new context when it goes on after a stop.
		var live atomic.Pointer[context.Context]
		live.Store(&ctx)
		if o.SetAsk != nil {
			recordAsk(o.SetAsk, req.TurnID, ask)
			defer recordAsk(o.SetAsk, req.TurnID, nil)
		}
		runner.Sink = sink
		// The web sink captures the core's error lines; the server turns them
		// into the short sanitized reason the terminal frame carries.
		runner.Err = io.Discard
		if capture, ok := sink.(io.Writer); ok {
			runner.Err = capture
		}
		runner.OpenConfirm = func(bool) (agent.Confirmer, func(), error) {
			return webConfirmer{ctx: func() context.Context { return *live.Load() }, ask: ask}, func() {}, nil
		}
		if o.MCPRuntime != nil {
			// A private MCP server's results must reach the remote main model
			// only after the page says yes; the neutral mcp_private question
			// goes through the same interactor as the plan questions.
			runner.MCPPrivateConfirm = MCPPrivatePrompt(ask)
		}
		// The model in the message box serves the turn, with the settings of this
		// moment: the clients and the profile always come from the same ones.
		done, err := useModel(o, runner, &req)
		if err != nil {
			fmt.Fprintln(runner.Err, "konsolai:", err)
			return turn.Result{ExitCode: 1, Reason: err.Error()}
		}
		defer done()
		runner.AskRemote = func(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
			if ask == nil {
				return interaction.Answer{Choice: interaction.ChoiceNo}, nil
			}
			return ask.Ask(ctx, q)
		}
		// The workspace is the session cwd for a new session and the stored
		// session cwd for a continued one; the server resolved it and the guard
		// root follows that directory exactly like the terminal started there.
		// A chat has no folder, and must not get the one of the server.
		cwd := o.CWD
		if req.CWD != "" || req.Kind == store.KindChat {
			cwd = req.CWD
		}
		// The web server always starts a new session or pins the one the page
		// selected; it never lets the core resume an older session by cwd or
		// idle time.
		req2 := turn.Request{
			Text: req.Text, Intent: req.Intent, Model: req.Model, Effort: req.Effort, SubAgents: req.SubAgents, Cwd: cwd, Kind: req.Kind,
			Plain: true, New: true, UpdateRouting: req.UpdateRouting,
			// The page supplies the whole conversation: no pasted previous
			// exchange, no previous-turn routing context and no local-file
			// fallback, so a new session starts empty.
			FullHistory: true,
			// The regenerate route replays the stored user row; the core must not
			// append a second one.
			ReuseUserMessage: req.ReuseUserMessage,
			BringBack:        req.BringBack,
			StartApp:         req.StartApp,
			StartAgain:       req.StartAgain,
			StartDev:         req.StartDev,
			Pictures:         req.Pictures,
		}
		if req.AfterStop != nil {
			req2.AfterStop = func(atQuestion bool) (context.Context, bool) {
				next, ok := req.AfterStop(atQuestion)
				if ok {
					live.Store(&next)
				}
				return next, ok
			}
		}
		if req.SessionID != "" {
			req2.SessionID = req.SessionID
		}
		if o.TurnRunner != nil {
			o.TurnRunner(runner)
		}
		return runner.RunTurn(ctx, req2)
	}
	return base, start
}

// useModel gives the runner of one turn the chosen model and its clients. The
// clients are copies: what a turn sets on them, such as the limit on parallel
// requests, never reaches a turn of another session. done keeps what the copies
// learned about their server.
func useModel(o WebStarterOptions, runner *turn.Runner, req *web.TurnRequest) (done func(), err error) {
	profile := runner.Profile
	if o.Config != nil {
		if now := o.Config.Snapshot(); now.Name != "" {
			profile = now
		}
	}
	entry, err := ResolvePageModel(profile, req.Model)
	if err != nil {
		return nil, err
	}
	main, fast := o.Client, o.FastClient
	if entry != strings.TrimSpace(profile.Roles.Main) {
		// A model chosen for this session does every step itself.
		profile.Roles.Main, profile.Roles.Fast, fast = entry, "", nil
	}
	if o.ModelClient != nil {
		if main, err = o.ModelClient(profile, entry, false); err != nil || main == nil {
			return nil, fmt.Errorf("the model %q cannot be used", entry)
		}
		if fast = nil; profile.FastOn() {
			if fast, err = o.ModelClient(profile, strings.TrimSpace(profile.Roles.Fast), true); err != nil {
				return nil, err
			}
		}
	} else if entry != strings.TrimSpace(runner.Profile.Roles.Main) {
		return nil, fmt.Errorf("the model %q cannot be used", entry)
	}
	if req.Model != "" {
		req.Model = entry
	}
	runner.Profile, runner.ProfileSet = profile, true
	runner.MainAnswers = true
	runner.Client, runner.FastClient = main.Copy(), fast.Copy()
	return func() {
		main.Learn(runner.Client)
		fast.Learn(runner.FastClient)
	}, nil
}

// recordAsk calls the turn's page-interactor hook, accepting either supported
// SetAsk signature. It keeps a sequential embedder's legacy hook working while
// the web entry uses the per-turn form.
func recordAsk(hook any, turnID string, ask interaction.Interactor) {
	switch fn := hook.(type) {
	case func(string, interaction.Interactor):
		fn(turnID, ask)
	case func(interaction.Interactor):
		fn(ask)
	}
}

// WebStarter returns the function web.Options.StartTurn wants: one shared
// runner, a per-turn sink and the neutral web interactor on each run.
func WebStarter(o WebStarterOptions) web.StartTurn {
	_, start := newWebStarter(o)
	return start
}

// MCPPrivatePrompt adapts the page interactor to the runner's private-server
// confirmation hook: the page sees the neutral mcp_private question and the
// corestate runtime remembers the answer. A nil interactor (no active turn)
// refuses without asking, so a private server is never enabled silently.
func MCPPrivatePrompt(ask interaction.Interactor) func(server string) (bool, error) {
	return func(server string) (bool, error) {
		if ask == nil {
			return false, nil
		}
		ans, err := ask.Ask(context.Background(), interaction.MCPPrivateQuestion(server))
		if err != nil {
			return false, err
		}
		return ans.Decision() == interaction.Approve, nil
	}
}

// webConfirmer adapts the neutral question seam to agent.Confirmer; the
// interaction.Policy already applied approve-all and the never-auto rules.
type webConfirmer struct {
	ctx func() context.Context
	ask interaction.Interactor
}

// Confirm asks about one action after the plan. Plan approval has its own
// method (ConfirmPlan), so a per-action confirmation never renders as a plan.
func (w webConfirmer) Confirm(title, preview string) (interaction.Decision, string, error) {
	return w.askQuestion(interaction.ConfirmActionQuestion(title, preview))
}

// ConfirmPlan asks to approve a proposed plan.
func (w webConfirmer) ConfirmPlan(title, preview string) (interaction.Decision, string, error) {
	return w.askQuestion(interaction.PlanApprovalQuestion(title, preview))
}
func (w webConfirmer) ConfirmForced(title, preview string) (interaction.Decision, string, error) {
	return w.askQuestion(interaction.OutsidePlanQuestion(title, preview))
}

// ConfirmSensitive asks the never-auto-answerable code-running write question.
// Without this method the agent falls back to ConfirmForced, which asks an
// outside_plan question the policy may auto-answer in all_safe mode.
func (w webConfirmer) ConfirmSensitive(title, preview string) (interaction.Decision, string, error) {
	return w.askQuestion(interaction.SensitiveWriteQuestion(title, preview))
}

// ConfirmRunWritten asks the never-auto-answerable run-a-written-file question;
// without it the agent refuses the run without ever asking the page.
func (w webConfirmer) ConfirmRunWritten(summary, preview string) (interaction.Decision, string, error) {
	return w.askQuestion(interaction.RunWrittenFileSummaryQuestion(summary, preview))
}

// AskQuestion asks a question of the sandbox. The page policy never answers it
// automatically.
func (w webConfirmer) AskQuestion(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	if w.ask == nil {
		return interaction.Answer{Choice: interaction.ChoiceReject}, nil
	}
	return w.ask.Ask(ctx, q)
}

// WatchCheck implements agent.CheckWatcher: the card goes away when the check
// ends.
func (w webConfirmer) WatchCheck(ctx context.Context, command string) bool {
	if w.ask == nil {
		return false
	}
	a, err := w.ask.Ask(ctx, interaction.CheckRunningQuestion(command))
	return err == nil && a.Choice == interaction.ChoiceSkip
}

// AskClarification asks the model's clarifying question on the page. The page
// policy never auto-answers it; Stop (or the widget's cancel) ends the turn.
func (w webConfirmer) AskClarification(question string, options []string) (agent.ClarifyAnswer, error) {
	return agent.AskClarificationVia(w.ctx(), w.ask, question, options)
}

// ConfirmServiceHint asks the page's ONE local-service question for a failed
// check command (B6). The answer is mapped to the core's retry/continue/stop
// decision; the core itself never starts the missing service and the check's
// recorded exit code is untouched.
func (w webConfirmer) ConfirmServiceHint(cmd, hostPort string) (agent.ServiceHintDecision, error) {
	if w.ask == nil {
		return agent.ServiceHintContinue, nil
	}
	ans, err := w.ask.Ask(w.ctx(), ServiceHintQuestion(cmd, hostPort))
	if err != nil {
		return agent.ServiceHintContinue, err
	}
	switch ans.Choice {
	case ServiceHintRetryChoice:
		return agent.ServiceHintRetry, nil
	case ServiceHintStopChoice:
		return agent.ServiceHintStop, nil
	default:
		return agent.ServiceHintContinue, nil
	}
}

func (w webConfirmer) askQuestion(q interaction.Question) (interaction.Decision, string, error) {
	if w.ask == nil {
		return interaction.Reject, "", nil
	}
	ans, err := w.ask.Ask(w.ctx(), q)
	if err != nil {
		return interaction.Cancelled, "", err
	}
	return ans.Decision(), "", nil
}

// AgentStarter returns the function the web server needs for
// POST /api/sessions/{session}/agents/{agent}/messages (group 3f): it validates
// one stored-agent follow-up and returns a runnable that continues the agent on
// its stored transcript. The run keeps the scout's read-only tools, stored
// model/effort and remaining budget, streams its frames through the turn sink
// (the page's normal SSE) and writes the merged transcript back to agent_runs.
// The lead conversation is never written to.
func AgentStarter(o WebStarterOptions) web.AgentTurnFunc {
	return func(ctx context.Context, req web.AgentTurnRequest) (web.AgentTurn, error) {
		runner := newWebRunner(o)
		done, err := useModel(o, runner, &web.TurnRequest{})
		if err != nil {
			return web.AgentTurn{}, &web.AgentTurnError{Status: http.StatusBadRequest, Code: "bad_request", Message: err.Error()}
		}
		profile := runner.Profile
		if profile.AgentsMode() == config.AgentsOff {
			return web.AgentTurn{}, &web.AgentTurnError{Status: http.StatusBadRequest, Code: "bad_request", Message: "sub-agents are off; turn them on in Settings"}
		}
		if budget := profile.AgentsTokenBudget(); budget > 0 && req.Run.TokensIn+req.Run.TokensOut >= budget {
			return web.AgentTurn{}, &web.AgentTurnError{Status: http.StatusConflict, Code: "conflict", Message: "agent budget exhausted"}
		}
		model := strings.TrimSpace(req.Run.Model)
		if model == "" {
			model = profile.AgentsModel()
		}
		if model != strings.TrimSpace(profile.Roles.Main) {
			if _, ok := profile.Models[model]; !ok {
				return web.AgentTurn{}, &web.AgentTurnError{Status: http.StatusBadRequest, Code: "bad_request", Message: "the agent's model is no longer configured"}
			}
		}
		cwd := req.CWD
		if strings.TrimSpace(cwd) == "" {
			cwd = o.CWD
		}
		return web.AgentTurn{Run: func(ctx context.Context, sink event.Sink) turn.Result {
			defer done()
			res, err := runner.ResumeStoredAgent(ctx, req.SessionID, cwd, req.Run, req.Text, sink)
			result := turn.Result{SessionID: req.SessionID, Intent: "lookup", Answer: res.Summary}
			if err != nil {
				result.ExitCode = 1
				result.Reason = err.Error()
				return result
			}
			if res.Status == event.AgentFailed {
				result.ExitCode = 1
				result.Reason = res.Err
			}
			return result
		}}, nil
	}
}
