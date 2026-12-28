package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/docrender"
	"github.com/SniksaX/Konsolai/internal/embed"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/look"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/rag"
	"github.com/SniksaX/Konsolai/internal/repl"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/trace"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

var _ agent.Confirmer = (*ui.Interactor)(nil)

// version is set at link time (-X main.version=...); version.go resolves it.
var version string

const (
	usageText = `usage: konsolai [--yes] [--allow-remote] [--profile NAME] [--config FILE] [--intent answer|lookup|act|build] [--trace] [--plain] [--version] [new] ["<request>"]
       konsolai /<command> [args]`

	noMemory = "memory is not configured (see ~/.config/konsolai/config.yaml)"
)

type command int

const (
	cmdRequest command = iota
	cmdHistory
	cmdUndo
	cmdFacts
	cmdPrune
	cmdRemember
	cmdForget
)

type invocation struct {
	Intent      string
	Request     string
	Yes         bool
	AllowRemote bool
	Profile     string
	New         bool
	Trace       bool
	Plain       bool
	Cmd         command
	FactScope   string
	FactID      int64
	Fact        string
	Endpoint    string
	Config      string
	Version     bool
	Slash       string
	SlashArgs   [8]string
	SlashN      int
}

var errRequest = errors.New(`request must be a single argument in double quotes, e.g. konsolai code "add a /health endpoint"`)

func parseArgs(args []string) (invocation, error) {
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	fs := flag.NewFlagSet("konsolai", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	yes := fs.Bool("yes", false, "auto-approve non-denylisted actions")
	allowRemote := fs.Bool("allow-remote", false, "explicitly allow remote models in a non-interactive run")
	profile := fs.String("profile", "", "config profile")
	configPath := fs.String("config", "", "config file")
	intent := fs.String("intent", "", "skip the router")
	trace := fs.Bool("trace", false, "print per-call timing and tokens")
	plain := fs.Bool("plain", false, "disable styled output")
	showVer := fs.Bool("version", false, "print version and exit")
	project := fs.Bool("project", false, "project-scoped fact")
	if err := fs.Parse(args); err != nil {
		return invocation{}, err
	}
	if *intent != "" && *intent != "answer" && *intent != "lookup" && *intent != "act" && *intent != "build" {
		return invocation{}, errRequest
	}
	rest := fs.Args()
	inv := invocation{Yes: *yes, AllowRemote: *allowRemote, Profile: *profile, Intent: *intent, Trace: *trace, Plain: *plain, Version: *showVer, Config: *configPath}
	if len(rest) == 0 {
		return inv, nil
	}
	if strings.HasPrefix(rest[0], "/") {
		inv.Slash = strings.TrimPrefix(rest[0], "/")
		args := rest[1:]
		if *project {
			args = append([]string{"--project"}, args...)
		}
		if len(args) > 8 {
			args = args[:8]
		}
		inv.SlashN = len(args)
		copy(inv.SlashArgs[:], args)
		return inv, nil
	}
	switch rest[0] {
	case "history":
		if len(rest) != 1 {
			return invocation{}, errRequest
		}
		inv.Cmd = cmdHistory
		return inv, nil
	case "undo":
		if len(rest) != 1 {
			return invocation{}, errRequest
		}
		inv.Cmd = cmdUndo
		return inv, nil
	case "facts":
		if len(rest) != 1 {
			return invocation{}, errRequest
		}
		inv.Cmd = cmdFacts
		return inv, nil
	case "prune":
		if len(rest) != 1 {
			return invocation{}, errRequest
		}
		inv.Cmd = cmdPrune
		return inv, nil
	case "remember":
		rest = rest[1:]
		if len(rest) > 0 && rest[0] == "--project" {
			*project = true
			rest = rest[1:]
		}
		if len(rest) != 1 || strings.TrimSpace(rest[0]) == "" {
			return invocation{}, errRequest
		}
		inv.Cmd = cmdRemember
		inv.Fact = rest[0]
		inv.FactScope = "user"
		if *project {
			inv.FactScope = "project"
		}
		return inv, nil
	case "forget":
		if len(rest) != 3 || (rest[1] != "user" && rest[1] != "project") {
			return invocation{}, errRequest
		}
		id, err := strconv.ParseInt(rest[2], 10, 64)
		if err != nil || id < 1 {
			return invocation{}, errRequest
		}
		inv.Cmd = cmdForget
		inv.FactScope = rest[1]
		inv.FactID = id
		return inv, nil
	}
	if rest[0] == "new" {
		inv.New = true
		rest = rest[1:]
	}
	if len(rest) == 0 {
		return inv, nil
	}
	if len(rest) != 1 {
		return invocation{}, errRequest
	}
	// 0.7.1 A14: terminal control sequences typed by the terminal itself are
	// not part of a request; a request made only of them is refused.
	inv.Request = repl.StripTerminalNoise(rest[0])
	if strings.TrimSpace(rest[0]) != "" && strings.TrimSpace(inv.Request) == "" {
		return invocation{}, errRequest
	}
	return inv, nil
}

func main() {
	look.Main() // in the sandbox this program looks at a page, and does nothing else
	os.Exit(run())
}

func run() int {
	defer pictures.EndProcess()
	if len(os.Args) > 1 && os.Args[1] == "web" {
		return runWebCommand(os.Args[2:])
	}
	installSecondInterruptExit()
	inv, err := parseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, usageText)
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
		}
		return 2
	}
	if inv.Version {
		fmt.Println(version)
		return 0
	}
	// A --config path must be the protected active file for the tool layer too.
	setActiveConfigFromFlag(inv.Config)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()

	// One config service per process: entry, the turn runner and the command
	// environment all share this instance. Tests and embedders that build a
	// runner without one keep the historical static profile.
	configSvc := configsvc.New(configsvc.Options{Flag: inv.Config, Profile: inv.Profile})
	prof, err := configSvc.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "konsolai:", err)
		return 1
	}
	if notice := configSvc.Notice(); notice != "" {
		fmt.Fprintln(os.Stderr, ui.Current().Muted(notice))
	}
	ui.ApplyUIOpts(prof.PaletteName(), prof.Appearance(), inv.Plain, prof.CodeHighlightOn(), prof.StripEmojiOn())
	// v0.8.3: --plain also turns the spinner off.
	ui.SetSpinnerOff(inv.Plain)
	theme.SetCursorColor(prof.CursorColorOn())
	docrender.SetRenderTimeout(time.Duration(prof.Docs.RenderTimeoutMS) * time.Millisecond)
	inv.Endpoint = prof.MainEndpoint()

	needMem := inv.Cmd == cmdUndo || inv.Cmd == cmdFacts || inv.Cmd == cmdPrune || inv.Cmd == cmdRemember || inv.Cmd == cmdForget
	var st *store.Store
	if prof.Database.URL == "" || !prof.MemoryOn() {
		if needMem {
			fmt.Fprintln(os.Stderr, noMemory)
			return 1
		}
	} else {
		clear := ui.StartAfter("loading memory", 300*time.Millisecond)
		opened, err := store.OpenWith(ctx, prof.Database.URL, store.OpenOptions{
			QueryTimeout:   prof.StoreQueryTimeout(),
			MigrateTimeout: prof.StoreMigrateTimeout(),
		})
		clear()
		if err != nil {
			if needMem {
				fmt.Fprintln(os.Stderr, "konsolai:", err)
				return 1
			}
			fmt.Fprintln(os.Stderr, ui.Dim(config.DisableLine(prof.Database.URL, err)))
		} else {
			st = opened
			defer st.Close()
		}
	}
	mem := memory.NewGuard(st, func(err error) {
		line := config.DisableLine(prof.Database.URL, err)
		var paused *config.HistoryPausedError
		if !errors.As(err, &paused) {
			line = storeDisabledStatusLine(line)
		}
		trace.Error("store", "guard stopped the store", "line", line, "error", err)
		fmt.Fprintln(os.Stderr, ui.Dim(line))
	})
	mem.SetIsolatedTimeout(prof.IsolatedTimeout())
	pruneHistory(ctx, mem.Service(), prof.Memory.RetentionDays, os.Stderr)
	// Dead-owner startup cleanup: one shared session/store function closes the
	// sessions a dead process left active, so a crash never leaves a session
	// "active" forever. Best-effort: it logs one line and the run continues.
	owner := store.CurrentOwner()
	turn.SetProcessOwner(owner)
	// The local short threshold applies only to pre-owner rows under this
	// project root and profile when no other Konsolai process is alive here.
	local := session.LocalContext{}
	if wd, werr := os.Getwd(); werr == nil {
		local = session.LocalContext{Profile: prof.Name, ProjectRoot: repo.Root(wd)}
	}
	session.CleanupDeadSessionsWithLocal(ctx, mem.Service(), owner, local, os.Stderr)

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "konsolai:", err)
		return 1
	}
	projectID := upsertProject(ctx, mem, cwd)

	client := llm.New(prof.MainEndpoint(), prof.MainModelID())
	applyModelOptions(client, prof, prof.Roles.Main)
	client.SetIdleTimeout(time.Duration(prof.LLM.IdleTimeoutSeconds) * time.Second)
	client.SetThinkKwargs(prof.MainThinking())
	if prof.Main().Context > 0 {
		client.PinContext(prof.Main().Context)
	}
	client.SetRetry(prof.LLM.Retries, time.Duration(prof.LLM.RetryWaitMS)*time.Millisecond)
	var fastClient *llm.Client
	if prof.FastOn() {
		fastClient = llm.NewFast(prof.FastEndpoint(), prof.FastModelID())
		applyModelOptions(fastClient, prof, prof.Roles.Fast)
		fastClient.SetIdleTimeout(time.Duration(prof.LLM.IdleTimeoutSeconds) * time.Second)
		fastClient.SetThinkKwargs(prof.FastThinking())
		if fm, ok := prof.FastModel(); ok && fm.Context > 0 {
			fastClient.PinContext(fm.Context)
		}
		fastClient.SetRetry(prof.LLM.Retries, time.Duration(prof.LLM.RetryWaitMS)*time.Millisecond)
	}
	// One engine per process: it checks the machine once.
	engine := sandbox.New(sandbox.Options{})
	sandboxInfo := commands.NewSandboxInfo(engine, repo.Root(cwd), func() bool { return configSvc.Snapshot().SandboxOff() })
	defer sandboxInfo.Close()
	runner := app.NewRunner(app.RunnerOptions{
		Profile:     prof,
		Config:      configSvc,
		Client:      client,
		FastClient:  fastClient,
		Mem:         mem,
		Out:         os.Stdout,
		Err:         os.Stderr,
		Version:     version,
		AllowRemote: inv.AllowRemote,
		Sandbox:     engine,
		SlashHelp:   commands.Default().SlashLines(),
		// One confirmation per process before a private MCP server's results
		// reach a remote main model; --yes skips it, a non-interactive run
		// refuses it and the runtime remembers either answer.
		MCPPrivateConfirm: mcpPrivatePrompt,
	})
	// The runtime exists even with no server configured: a /set mcp add in this
	// process registers its server in the live manager, no restart.
	var mcpRT *turn.MCPRuntime
	if rt, mcpErr := turn.NewMCPRuntime(prof, cwd, version); mcpErr != nil {
		fmt.Fprintln(os.Stderr, "konsolai: mcp:", mcpErr)
	} else {
		mcpRT = rt
		runner.MCPRuntime = rt
		defer rt.Close()
	}
	isRepl := inv.Slash == "" && inv.Cmd == cmdRequest && strings.TrimSpace(inv.Request) == "" && stdinIsTTY() && stdoutIsTTY()
	// One terminal event sink per frontend; the REPL reuses this runner.
	terminalSink := ui.NewEventSink(ui.EventSinkOptions{
		Out:          os.Stdout,
		Err:          os.Stderr,
		Plain:        inv.Plain,
		Panel:        prof.AnswerPanelOn(),
		JSONMaxLines: prof.JSONMaxLines(),
		Trace:        inv.Trace,
		ShowSummary:  prof.ShowStatsLine(),
		// v0.8.3: the step transcript is drawn only on a color terminal; a
		// piped run, --plain and NO_COLOR keep the historical bytes.
		Transcript: ui.TranscriptEnabled(inv.Plain),
	})
	runner.Sink = terminalSink
	runner.Err = terminalSink.GuardWriter(os.Stderr)
	if !isRepl {
		// The turn's own lines erase the transcript's to-do block first.
		runner.Out = terminalSink.GuardWriter(os.Stdout)
	}
	// The one-shot confirmation prompt must pause a running spinner too.
	config.SetRemoteGateHooks(ui.PauseLive, ui.ResumeLive)
	// One-shot runs ask the remote-model and private-server questions through
	// the same terminal interactor the REPL uses; the REPL installs its own
	// interactor and keeps the historical stdin private-server prompt.
	interactor := ui.NewInteractor(ui.InteractorOptions{AutoApprove: func() bool { return inv.Yes || prof.Agent.Approve == "all_safe" }})
	// The frontend owns every terminal byte: the runner asks this interactor
	// for plan answers and the terminal sink for tool progress.
	runner.OpenConfirm = func(bool) (agent.Confirmer, func(), error) {
		return withServiceHint(interactor, isRepl), func() {}, nil
	}
	if !isRepl {
		runner.AskRemote = interactor.Ask
		if note := st.Updated(); note != "" {
			fmt.Fprintln(os.Stderr, ui.Current().Muted(note))
		}
	}
	runner.ToolBusy = ui.ToolBusy
	runner.ToolQuiet = func(label string, silence time.Duration) tools.QuietSink { return ui.ToolQuiet(label, silence) }
	// One corestate runtime per process: the remote decision, the MCP private
	// answers and the llm policy memory live here and are passed down. The REPL
	// installs its own prompt hook on top of it while it runs.
	rtOpts := corestate.Options{
		RemoteInteractive: func() bool { return promptAnswerable(ui.PromptLineFromEditor() != nil, stdinIsTTY()) },
		RemoteCommandHint: isRepl,
	}
	if !isRepl {
		rtOpts.RemotePrompt = func(host string) (bool, error) {
			return interactor.AskRemote(ctx, host, config.Runtime().Remote().Pictures(host))
		}
	}
	rt := corestate.New(rtOpts)
	config.SetRuntime(rt)
	defer config.SetRuntime(nil)
	client.SetRuntime(rt)
	if fastClient != nil {
		fastClient.SetRuntime(rt)
	}
	runner.Runtime = rt
	if mcpRT != nil {
		mcpRT.SetRuntime(rt)
	}
	if !isRepl && promptAnswerable(ui.PromptLineFromEditor() != nil, stdinIsTTY()) {
		runner.MCPPrivateConfirm = func(server string) (bool, error) {
			return interactor.AskMCPPrivate(ctx, server)
		}
	}
	var emb *embed.Client
	if st != nil && prof.RAGEnabled() {
		if !st.RAGAvailable(ctx) {
			fmt.Fprintln(os.Stderr, ui.Current().Warn("rag unavailable"))
		} else {
			emb = embed.New(prof.EmbedURL(), prof.RerankURL())
			emb.SetBatch(prof.RAG.EmbedBatch)
			ing := rag.New(st, emb, prof.Name)
			ing.SetNoticeFormat(ui.RAGNotice)
			ing.SetTune(rag.TuneFrom(prof))
			ing.SetNotice(ui.BackgroundWriter(os.Stderr))
			runner.Ingest = ing
			runner.Embed = emb
			if isRepl {
				ing.Start()
				defer ing.Stop()
			} else if inv.Slash == "" && inv.Cmd == cmdRequest {
				defer func() {
					n := ing.Flush(context.Background(), rag.FlushCap)
					if inv.Trace && n > 0 {
						fmt.Fprintf(os.Stderr, "rag: dropped %d pending items\n", n)
					}
				}()
			}
		}
	}

	if isRepl {
		// Apps outlive a turn, so only the REPL can start them. SIGTERM ends them
		// at once: the prompt may wait for a key before it returns.
		exitOnHangup()
		defer processApps.Close(apps.StopGrace)
		context.AfterFunc(ctx, func() { processApps.Close(apps.StopGrace) })
		runner.Apps = processApps
		env := commandEnv(runner, mem, prof, cwd, projectID, inv, emb, configSvc)
		env.Sandbox, env.Apps = sandboxInfo, processApps
		if mcpRT != nil {
			env.MCP = mcpStatusAdapter{rt: mcpRT}
		}
		env.InRepl = true
		model := prof.MainModelID()
		if id, err := client.ResolveModel(ctx); err == nil && id != "" {
			model = id
		}
		return repl.Run(ctx, repl.Config{
			Runner: runner, Env: env, Reg: commands.Default(),
			Version: version, Model: model, Out: os.Stdout, Err: os.Stderr,
			Trace: inv.Trace, Notice: st.Updated(),
		})
	}

	if inv.Slash != "" || inv.Cmd != cmdRequest {
		env := commandEnv(runner, mem, prof, cwd, projectID, inv, emb, configSvc)
		env.Sandbox = sandboxInfo
		if mcpRT != nil {
			env.MCP = mcpStatusAdapter{rt: mcpRT}
		}
		name, args := inv.Slash, inv.SlashArgs[:inv.SlashN]
		if inv.Slash == "" {
			name, args = bareCommand(inv)
			commands.NoteUseSlash(os.Stderr, name)
		}
		return commands.Default().Dispatch(ctx, env, name, args)
	}

	inv, err = resolveRequest(inv)
	if err != nil {
		fmt.Fprintln(os.Stderr, usageText)
		fmt.Fprintln(os.Stderr, err)
		return 2
	}

	turnCtx, cancel := ui.InterruptContext(ctx)
	defer cancel()
	if line := sandboxInfo.Notice(turnCtx); line != "" {
		fmt.Fprintln(os.Stderr, ui.Current().Warn(line))
	}
	res := runner.RunTurn(turnCtx, turn.Request{
		Text: inv.Request, Intent: inv.Intent, Yes: inv.Yes,
		Trace: inv.Trace, Plain: inv.Plain, New: inv.New, Cwd: cwd,
		// A piped/redirected stdout is plain text: no intent/status badge.
		NoBadge: !stdoutIsTTY(),
	})
	return res.ExitCode
}

// installSecondInterruptExit makes a second SIGINT within the same turn exit
// immediately, after the first one has already asked the turn to stop. A turn
// that asks what happens to its changes has answered the first one.
func installSecondInterruptExit() {
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, os.Interrupt)
	go func() {
		for range ch {
			if !ui.InterruptSkips() && ui.SecondInterrupt() {
				exitNow(130)
			}
		}
	}()
}

func commandEnv(runner *turn.Runner, mem *memory.Guard, prof config.Profile, cwd string, projectID *int64, inv invocation, emb *embed.Client, configSvc *configsvc.Service) *commands.Env {
	env := &commands.Env{
		Runner:     runner,
		Mem:        mem,
		Profile:    prof,
		Out:        os.Stdout,
		Err:        os.Stderr,
		Cwd:        cwd,
		Yes:        inv.Yes,
		Version:    version,
		Plain:      inv.Plain,
		Embed:      emb,
		ProjectID:  projectID,
		ConfigPath: configSvc.Path(),
		ConfigSvc:  configSvc,
		Remember: func(ctx context.Context, args []string) int {
			scope := "user"
			if len(args) > 0 && args[0] == "--project" {
				scope = "project"
				args = args[1:]
			}
			if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
				fmt.Fprintln(os.Stderr, `usage: /remember [--project] "<fact>"`)
				return 2
			}
			return runRemember(ctx, mem, prof.Name, projectID, args[0], scope)
		},
		Facts: func(ctx context.Context) int {
			return runFacts(ctx, mem, prof.Name, projectID)
		},
		Forget: func(ctx context.Context, args []string) int {
			if len(args) != 2 {
				fmt.Fprintln(os.Stderr, "usage: /forget user|project <id>")
				return 2
			}
			id, err := strconv.ParseInt(args[1], 10, 64)
			if err != nil || id < 1 {
				fmt.Fprintln(os.Stderr, "usage: /forget user|project <id>")
				return 2
			}
			return runForget(ctx, mem, args[0], id)
		},
		Prune: func(ctx context.Context) int {
			return runPrune(ctx, mem, prof.Memory.RetentionDays)
		},
	}
	env.Undo = func(ctx context.Context, ia interaction.Interactor) int {
		return runUndo(ctx, mem, projectID, cwd, inv.Yes, ia, env.CurrentSession)
	}
	return env
}

func bareCommand(inv invocation) (string, []string) {
	switch inv.Cmd {
	case cmdHistory:
		return "history", nil
	case cmdUndo:
		return "undo", nil
	case cmdFacts:
		return "facts", nil
	case cmdPrune:
		return "prune", nil
	case cmdRemember:
		if inv.FactScope == "project" {
			return "remember", []string{"--project", inv.Fact}
		}
		return "remember", []string{inv.Fact}
	case cmdForget:
		return "forget", []string{inv.FactScope, strconv.FormatInt(inv.FactID, 10)}
	default:
		return "", nil
	}
}

func upsertProject(ctx context.Context, mem *memory.Guard, cwd string) *int64 {
	return turn.UpsertProject(ctx, mem, cwd)
}

type resumeCandidate = turn.ResumeCandidate

func findCandidates(ctx context.Context, mem *memory.Guard, prof config.Profile, projectID *int64, cwd string) []resumeCandidate {
	return turn.FindCandidates(ctx, mem, prof, projectID, cwd)
}

func applyResume(inv invocation, dec intent.Decision, cands []resumeCandidate) resumeCandidate {
	return turn.ApplyResume(inv.New, dec, cands)
}

func thinkingFor(dec intent.Decision, buildThinking string) agent.ThinkingPolicy {
	return turn.ThinkingFor(dec, buildThinking, turn.ThinkAuto)
}

func sanitizeAnswerHistory(hist []llm.Message) []llm.Message {
	return turn.SanitizeAnswerHistory(hist)
}

func modelErrorLine(endpoint string, err error, trace bool) string {
	return turn.ModelErrorLine(endpoint, err, trace)
}

// applyModelOptions copies one model's auth and request quirks onto a client.
func applyModelOptions(c *llm.Client, prof config.Profile, name string) {
	if c == nil {
		return
	}
	m, ok := prof.Models[name]
	if !ok {
		return
	}
	c.SetAPIKey(prof.APIKeyResolver(name))
	c.SetModelName(name)
	c.SetProviderWindow(m.ProviderWindow())
	c.SetMaxTokensField(m.TokensField())
	c.SetSendTemperature(m.SendsTemperature())
	c.SetReasoningHeadroom(prof.ThinkingMaxTokens(), prof.ReasoningHeadroomFor(name) > 0)
	c.SetThinkingOff(m.ThinkingOff())
	c.SetThinkingMode(m.ChatThinking())
	c.SetReasoningEffort(m.ChatReasoningEffort())
}

// pruneHistory applies the retention at startup. A failure is only reported:
// the prune runs again at the next start and the history stays on.
func pruneHistory(ctx context.Context, svc interface {
	PruneIfDue(context.Context, int) error
}, days int, errw io.Writer) {
	if svc == nil {
		return
	}
	if err := svc.PruneIfDue(ctx, days); err != nil && ctx.Err() == nil {
		trace.Error("store", "prune failed", "error", err)
		fmt.Fprintln(errw, "konsolai: old history was not cleaned up:", err)
	}
}

// storeDisabledStatusLine is the one TUI status-bar line shown when the store
// guard disables persistence at runtime: the reason plus where the trace lives.
func storeDisabledStatusLine(reason string) string {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "store error"
	}
	return "store disabled: " + reason + " · see trace log"
}
