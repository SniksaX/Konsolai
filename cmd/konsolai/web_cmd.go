package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/trace"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// databaseWait is how long the start waits for a database that is still starting.
// Without it nothing of this run would be saved.
const databaseWait = 10 * time.Second

// runWebCommand serves the local web UI. It is the "web" subcommand and is
// handled before the normal request parser because "web" is not a request.
func runWebCommand(args []string) int {
	fs := flag.NewFlagSet("web", flag.ContinueOnError)
	port := fs.Int("port", 0, "listen port (0 picks a free one)")
	noOpen := fs.Bool("no-open", false, "do not open a browser")
	maxTurns := fs.Int("max-turns", web.DefaultMaxTurns, "maximum number of turns running at once in this process")
	traceFlag := fs.Bool("trace", false, "write structured trace logs to stderr and the state-dir log file")
	traceFull := fs.Bool("trace-full", false, "keep every model call whole in the state dir, for debugging")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *port < 0 || *port > 65535 {
		fmt.Fprintln(os.Stderr, "konsolai web: invalid port")
		return 2
	}
	if *maxTurns < 1 {
		fmt.Fprintln(os.Stderr, "konsolai web: --max-turns must be at least 1")
		return 2
	}
	full := *traceFull || trace.FullFromEnv()
	if *traceFlag || full || trace.EnabledFromEnv() {
		var out io.Writer = os.Stderr
		if full && !*traceFlag {
			out = io.Discard // the file has all of it
		}
		logger, traceErr := trace.Open(memory.StateDir(), out)
		if traceErr != nil {
			fmt.Fprintln(os.Stderr, "konsolai web: trace:", traceErr)
			return 1
		}
		trace.Install(logger)
		defer logger.Close()
		fmt.Fprintf(os.Stderr, "konsolai web: trace log %s\n", logger.Path())
		if full {
			trace.KeepCalls(true)
			defer trace.KeepCalls(false)
			fmt.Fprintf(os.Stderr, "konsolai web: keeps every model call, with your files and messages in it, in %s\n", trace.CallsDir())
		}
	}
	configSvc := configsvc.New(configsvc.Options{})
	profile, err := configSvc.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "konsolai web:", err)
		return 1
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "konsolai web:", err)
		return 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, syscall.SIGTERM, os.Interrupt)
	defer signal.Stop(sigs)
	go func() {
		<-sigs
		cancel()
		<-sigs
		exitNow(130)
	}()
	exitOnHangup()

	history := "not-saved"
	var svc session.Service
	var st *store.Store
	if strings.TrimSpace(profile.Database.URL) != "" {
		st, err = store.OpenWhenReady(ctx, profile.Database.URL, databaseWait, func() {
			fmt.Fprintf(os.Stderr, "konsolai web: the database is not ready yet; waiting up to %d seconds, Ctrl+C stops\n", int(databaseWait.Seconds()))
		})
		if ctx.Err() != nil {
			if err == nil {
				st.Close()
			}
			return 130
		}
		if err != nil {
			var schemaErr *store.SchemaError
			if errors.As(err, &schemaErr) {
				trace.Error("store", "schema check refused startup", "error", err)
				fmt.Fprintln(os.Stderr, "konsolai web:", err)
				return 1
			}
			trace.Error("store", "connect failed", "error", err)
			fmt.Fprintln(os.Stderr, "konsolai web: memory disabled:", err)
		} else {
			defer st.Close()
			if note := st.Updated(); note != "" {
				fmt.Fprintln(os.Stderr, "konsolai web:", note)
			}
			svc = session.NewPostgres(st)
			history = "saved"
		}
	}
	if svc == nil {
		svc = session.NewMemory(session.MemoryOptions{})
	}
	approvalName := strings.TrimSpace(profile.Agent.Approve)
	if approvalName == "" {
		approvalName = "ask"
	}
	registerConfigSecrets(profile)
	trace.Info("config", "resolved", "root", filepath.Clean(cwd), "profile", profile.Name,
		"model", profile.MainModelID(), "approval", approvalName, "history", history)
	var storeWarningMu sync.Mutex
	storeWarning := ""
	onStoreFail := func(err error) {
		line := config.DisableLine(profile.Database.URL, err)
		storeWarningMu.Lock()
		storeWarning = line
		storeWarningMu.Unlock()
		trace.Error("store", "guard stopped the store", "line", line, "error", err)
	}
	// Turns record into the service the page reads, database or not.
	mem := memory.NewGuardService(svc, onStoreFail)
	if st != nil {
		mem = memory.NewGuard(st, onStoreFail)
	}
	mem.SetOnResume(func() {
		storeWarningMu.Lock()
		storeWarning = ""
		storeWarningMu.Unlock()
	})
	mem.SetIsolatedTimeout(profile.IsolatedTimeout())
	pruneHistory(ctx, mem.Service(), profile.Memory.RetentionDays, os.Stderr)
	// Chats run side by side here. Each asks its own questions, and an answer
	// counts for that chat only. There is no prompt for a call without a chat.
	rt := corestate.New(corestate.Options{PerChat: true, RemoteInteractive: func() bool { return true }})
	// The private MCP-server confirmation reaches the page through the same
	// interactor as the plan questions; turn.Runner rebinds the hook per turn.
	var mcpRT *turn.MCPRuntime
	if m, mcpErr := turn.NewMCPRuntime(profile, filepath.Clean(cwd), version); mcpErr != nil {
		fmt.Fprintln(os.Stderr, "konsolai web: mcp:", mcpErr)
	} else {
		mcpRT = m
		defer mcpRT.Close()
	}
	// One engine per process: it checks the machine once.
	engine := sandbox.New(sandbox.Options{})
	sandboxInfo := commands.NewSandboxInfo(engine, repo.Root(cwd), func() bool { return configSvc.Snapshot().SandboxOff() })
	defer sandboxInfo.Close()
	sandboxInfo.Label() // starts the check, so the page finds the answer
	build := func(profile config.Profile) *webCore {
		return newWebCore(app.WebStarterOptions{
			Profile: profile, Config: configSvc, Mem: mem, Runtime: rt, MCPRuntime: mcpRT,
			Version: version, CWD: filepath.Clean(cwd), Sandbox: engine, Apps: processApps,
		})
	}
	// Everything built from the profile sits behind one pointer: the first-run
	// setup replaces it once, after it wrote the config file. Database, MCP and
	// approval settings cannot change there, so they stay as started.
	var core atomic.Pointer[webCore]
	core.Store(build(profile))
	// The page command API runs only Data-class commands from the same registry
	// the terminal dispatches. The Env writers are discarded and the interactor
	// is the non-interactive policy: a command question is refused instead of
	// blocking or reading a terminal, and no shell, tool or model path is
	// reachable from the route.
	commandEnv := func(context.Context) *commands.Env {
		return &commands.Env{
			Profile: core.Load().profile, Cwd: filepath.Clean(cwd), Version: version,
			Mem: mem, ConfigSvc: configSvc, Sandbox: sandboxInfo, Apps: processApps,
			Out: io.Discard, Err: io.Discard,
			Interactor: interaction.NewNonInteractive(false),
		}
	}
	// One owner identity for this process: the startup cleanup uses it to tell a
	// dead owner from a live one, and every turn stamps it on the session row.
	owner := store.CurrentOwner()
	turn.SetProcessOwner(owner)
	// GET /api/status probes the endpoint behind each exposed model name. The
	// endpoint and key stay in this package; the page only gets the label.
	statusProbe := func(ctx context.Context, name, model string) llm.ProbeResult {
		profile := configSvc.Snapshot()
		entry, err := app.ResolvePageModel(profile, name)
		if err != nil {
			return llm.ProbeResult{Kind: llm.ProbeUnreachable, Err: err}
		}
		c := llm.New(profile.Models[entry].Endpoint, model)
		applyModelOptions(c, profile, entry)
		c.SetProbeTimeout(profile.ProbeTimeout())
		c.SetRemoteProbeTimeout(profile.RemoteProbeTimeout())
		return c.Probe(ctx)
	}
	approval := strings.TrimSpace(profile.Agent.Approve)
	if approval == "" {
		approval = "ask"
	}
	// The settings page reads and writes the same process config service the
	// terminal uses; its model probe is the same welcome-style probe.
	web.ConfigureConfig(web.ConfigWiring{
		Service: configSvc,
		Probe: func(ctx context.Context, name string, m config.Model) llm.ProbeResult {
			profile := configSvc.Snapshot()
			c := llm.New(m.Endpoint, m.Model)
			applyModelOptions(c, profile, name)
			c.SetProbeTimeout(profile.ProbeTimeout())
			c.SetRemoteProbeTimeout(profile.RemoteProbeTimeout())
			res := c.Probe(ctx)
			if res.Kind == llm.ProbeOK {
				if _, err := c.ResolveModel(ctx); err == nil {
					if n, from := c.Window(); from == llm.WindowFromServer {
						res.Context = n
					}
				}
			}
			return res
		},
	})
	_, err = web.Serve(ctx, web.RunOptions{
		Options: web.Options{
			Sessions:    svc,
			Owner:       owner,
			CWD:         filepath.Clean(cwd),
			Profile:     profile.Name,
			Version:     version,
			History:     history,
			Approval:    approval,
			LiveModels:  func() []web.Model { return app.WebModelRows(configSvc.Snapshot()) },
			StatusProbe: statusProbe,
			Commands:    &web.CommandsOptions{Registry: commands.Default(), Env: commandEnv},
			ProjectID: func(ctx context.Context, dir string) *int64 {
				return turn.UpsertProject(ctx, mem, dir)
			},
			Port:     *port,
			MaxTurns: *maxTurns,
			Apps:     processApps,
			StartTurn: func(ctx context.Context, req web.TurnRequest, sink event.Sink, ask interaction.Interactor) turn.Result {
				return core.Load().startTurn(ctx, req, sink, ask)
			},
			StartAgentTurn: func(ctx context.Context, req web.AgentTurnRequest) (web.AgentTurn, error) {
				return core.Load().startAgentTurn(ctx, req)
			},
			SuggestTeam: func(ctx context.Context, words string, noFolder bool, offline []string) (turn.Suggestion, error) {
				return core.Load().suggestTeam(ctx, words, noFolder, offline)
			},
			Setup: &web.SetupOptions{
				Test: func(ctx context.Context, m config.Model) error {
					return testSetupModel(ctx, core.Load().profile, m)
				},
				Reload: func(cfg config.Config) []web.Model {
					mcpRT.UseProfile(cfg)
					core.Store(build(cfg))
					return app.WebModelRows(cfg)
				},
			},
			Sandbox:   sandboxInfo.Label,
			SandboxOn: sandboxInfo.On,
			SandboxWhy: func() (string, string) {
				return sandboxInfo.Why(context.Background())
			},
			StoreWarning: func() string {
				storeWarningMu.Lock()
				defer storeWarningMu.Unlock()
				return storeWarning
			},
		},
		NoOpen: *noOpen,
	}, func(url string) { fmt.Println(url) })
	if errors.Is(err, web.ErrTurnRunning) {
		// The turn still uses the store, so the process ends with it open.
		fmt.Fprintln(os.Stderr, "konsolai web: "+err.Error()+". What it had stored is kept.")
		sandboxInfo.Close()
		if mcpRT != nil {
			mcpRT.Close()
		}
		exitNow(0)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "konsolai web:", err)
		return 1
	}
	return 0
}

// registerConfigSecrets teaches the trace redactor the DSN password and every
// configured provider environment key value. Never logs the values.
func registerConfigSecrets(profile config.Profile) {
	values := make([]string, 0, len(profile.Models)+1)
	if strings.TrimSpace(profile.Database.URL) != "" {
		if parsed, err := url.Parse(profile.Database.URL); err == nil && parsed.User != nil {
			if password, ok := parsed.User.Password(); ok && password != "" {
				values = append(values, password)
			}
		}
	}
	for _, model := range profile.Models {
		if env := strings.TrimSpace(model.APIKeyEnv); env != "" {
			if value := strings.TrimSpace(os.Getenv(env)); value != "" {
				values = append(values, value)
			}
		}
	}
	trace.AddSecret(values...)
}
