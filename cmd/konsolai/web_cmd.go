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
	"syscall"
	"time"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/trace"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// runWebCommand serves the local web UI. It is the "web" subcommand and is
// handled before the normal request parser because "web" is not a request.
func runWebCommand(args []string) int {
	fs := flag.NewFlagSet("web", flag.ContinueOnError)
	port := fs.Int("port", 0, "listen port (0 picks a free one)")
	noOpen := fs.Bool("no-open", false, "do not open a browser")
	maxTurns := fs.Int("max-turns", web.DefaultMaxTurns, "maximum number of turns running at once in this process")
	traceFlag := fs.Bool("trace", false, "write structured trace logs to stderr and the state-dir log file")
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
	if *traceFlag || trace.EnabledFromEnv() {
		logger, traceErr := trace.Open(memory.StateDir(), os.Stderr)
		if traceErr != nil {
			fmt.Fprintln(os.Stderr, "konsolai web: trace:", traceErr)
			return 1
		}
		trace.Install(logger)
		defer logger.Close()
		fmt.Fprintf(os.Stderr, "konsolai web: trace log %s\n", logger.Path())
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
		os.Exit(130)
	}()

	history := "not-saved"
	var svc session.Service
	var st *store.Store
	if strings.TrimSpace(profile.Database.URL) != "" {
		st, err = store.Open(ctx, profile.Database.URL)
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
	mem := memory.NewGuard(st, func(err error) {
		line := config.DisableLine(profile.Database.URL, err)
		storeWarningMu.Lock()
		storeWarning = line
		storeWarningMu.Unlock()
		trace.Error("store", "guard stopped the store", "line", line, "error", err)
	})
	mem.SetOnResume(func() {
		storeWarningMu.Lock()
		storeWarning = ""
		storeWarningMu.Unlock()
	})
	mem.SetIsolatedTimeout(profile.IsolatedTimeout())
	pruneHistory(ctx, mem.Service(), profile.Memory.RetentionDays, os.Stderr)
	client := llm.New(profile.MainEndpoint(), profile.MainModelID())
	applyModelOptions(client, profile, profile.Roles.Main)
	client.SetIdleTimeout(time.Duration(profile.LLM.IdleTimeoutSeconds) * time.Second)
	client.SetThinkKwargs(profile.MainThinking())
	if profile.Main().Context > 0 {
		client.PinContext(profile.Main().Context)
	}
	client.SetRetry(profile.LLM.Retries, time.Duration(profile.LLM.RetryWaitMS)*time.Millisecond)
	var fastClient *llm.Client
	if profile.FastOn() {
		fastClient = llm.NewFast(profile.FastEndpoint(), profile.FastModelID())
		applyModelOptions(fastClient, profile, profile.Roles.Fast)
		fastClient.SetIdleTimeout(time.Duration(profile.LLM.IdleTimeoutSeconds) * time.Second)
		fastClient.SetThinkKwargs(profile.FastThinking())
		if fm, ok := profile.FastModel(); ok && fm.Context > 0 {
			fastClient.PinContext(fm.Context)
		}
		fastClient.SetRetry(profile.LLM.Retries, time.Duration(profile.LLM.RetryWaitMS)*time.Millisecond)
	}
	// Concurrent turns each have their own page interactor. The remote-use
	// decision is one process decision (corestate.Runtime), so the question of
	// whichever running turn is reachable answers it; the runtime remembers the
	// answer for every later turn.
	var askMu sync.Mutex
	activeAsks := map[string]interaction.Interactor{}
	setActiveAsk := func(turnID string, ask interaction.Interactor) {
		askMu.Lock()
		defer askMu.Unlock()
		if ask == nil {
			delete(activeAsks, turnID)
			return
		}
		activeAsks[turnID] = ask
	}
	remoteAsk := func(host string) (bool, error) {
		askMu.Lock()
		var ask interaction.Interactor
		for _, candidate := range activeAsks {
			ask = candidate
			break
		}
		askMu.Unlock()
		return web.RemotePrompt(ask)(host)
	}
	rt := corestate.New(corestate.Options{RemotePrompt: remoteAsk, RemoteInteractive: func() bool { return true }})
	client.SetRuntime(rt)
	if fastClient != nil {
		fastClient.SetRuntime(rt)
	}
	// The private MCP-server confirmation reaches the page through the same
	// interactor as the plan questions; turn.Runner rebinds the hook per turn.
	var mcpRT *turn.MCPRuntime
	if m, mcpErr := turn.NewMCPRuntime(profile, filepath.Clean(cwd), version); mcpErr != nil {
		fmt.Fprintln(os.Stderr, "konsolai web: mcp:", mcpErr)
	} else {
		mcpRT = m
		defer mcpRT.Close()
	}
	// A page-selected model gets its own client; the endpoint and key stay in
	// this entry, the runner only names the model. Clients are cached for the
	// process and the runner attaches the corestate runtime per turn.
	var modelMu sync.Mutex
	modelClients := map[string]*llm.Client{}
	modelClient := func(name string) (*llm.Client, error) {
		modelMu.Lock()
		defer modelMu.Unlock()
		if c, ok := modelClients[name]; ok {
			return c, nil
		}
		m, ok := profile.Models[name]
		if !ok {
			return nil, fmt.Errorf("unknown model %q", name)
		}
		c := llm.New(m.Endpoint, m.Model)
		applyModelOptions(c, profile, name)
		c.SetIdleTimeout(time.Duration(profile.LLM.IdleTimeoutSeconds) * time.Second)
		c.SetThinkKwargs(m.ThinkingKwargs)
		if m.Context > 0 {
			c.PinContext(m.Context)
		}
		c.SetRetry(profile.LLM.Retries, time.Duration(profile.LLM.RetryWaitMS)*time.Millisecond)
		modelClients[name] = c
		return c, nil
	}
	webStarterOptions := app.WebStarterOptions{
		Profile: profile, Config: configSvc, Client: client, FastClient: fastClient, Mem: mem,
		Runtime: rt, MCPRuntime: mcpRT, ModelClient: modelClient,
		Version: version, CWD: filepath.Clean(cwd), SetAsk: setActiveAsk,
	}
	startTurn := app.WebStarter(webStarterOptions)
	startAgentTurn := app.AgentStarter(webStarterOptions)
	// The page command API runs only Data-class commands from the same registry
	// the terminal dispatches. The Env writers are discarded and the interactor
	// is the non-interactive policy: a command question is refused instead of
	// blocking or reading a terminal, and no shell, tool or model path is
	// reachable from the route.
	commandEnv := func(context.Context) *commands.Env {
		return &commands.Env{
			Profile: profile, Cwd: filepath.Clean(cwd), Version: version,
			Mem: mem, ConfigSvc: configSvc,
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
		role := profile.Roles.Main
		endpoint := profile.MainEndpoint()
		if strings.EqualFold(strings.TrimSpace(name), "fast") {
			role = profile.Roles.Fast
			endpoint = profile.FastEndpoint()
		}
		c := llm.New(endpoint, model)
		applyModelOptions(c, profile, role)
		c.SetProbeTimeout(profile.ProbeTimeout())
		c.SetRemoteProbeTimeout(profile.RemoteProbeTimeout())
		return c.Probe(ctx)
	}
	models := []web.Model{{
		Name:   "main",
		Model:  profile.MainModelID(),
		Remote: config.URLIsRemote(profile.MainEndpoint()),
		Status: "checking",
	}}
	if ep := strings.TrimSpace(profile.FastEndpoint()); ep != "" {
		models = append(models, web.Model{
			Name:   "fast",
			Model:  profile.FastModelID(),
			Remote: config.URLIsRemote(ep),
			Status: "checking",
		})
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
			c := llm.New(m.Endpoint, m.Model)
			applyModelOptions(c, profile, name)
			c.SetProbeTimeout(profile.ProbeTimeout())
			c.SetRemoteProbeTimeout(profile.RemoteProbeTimeout())
			return c.Probe(ctx)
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
			Models:      models,
			StatusProbe: statusProbe,
			Commands:    &web.CommandsOptions{Registry: commands.Default(), Env: commandEnv},
			ProjectID: func(ctx context.Context, dir string) *int64 {
				return turn.UpsertProject(ctx, mem, dir)
			},
			Port:           *port,
			MaxTurns:       *maxTurns,
			StartTurn:      startTurn,
			StartAgentTurn: startAgentTurn,
			StoreWarning: func() string {
				storeWarningMu.Lock()
				defer storeWarningMu.Unlock()
				return storeWarning
			},
		},
		NoOpen: *noOpen,
	}, func(url string) { fmt.Println(url) })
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
