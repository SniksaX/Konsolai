package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// runWebCommand serves the local web UI. It is the "web" subcommand and is
// handled before the normal request parser because "web" is not a request.
// webConfirmer adapts the neutral question seam to agent.Confirmer. The
// interaction.Policy has already applied the never-auto and approve-all rules.
type webConfirmer struct {
	ctx context.Context
	ask interaction.Interactor
}

func (w webConfirmer) Confirm(title, preview string) (interaction.Decision, string, error) {
	return w.askQuestion(interaction.PlanApprovalQuestion(title, preview))
}

func (w webConfirmer) ConfirmForced(title, preview string) (interaction.Decision, string, error) {
	return w.askQuestion(interaction.OutsidePlanQuestion(title, preview))
}

func (w webConfirmer) askQuestion(q interaction.Question) (interaction.Decision, string, error) {
	if w.ask == nil {
		return interaction.Reject, "", nil
	}
	ans, err := w.ask.Ask(w.ctx, q)
	if err != nil {
		return interaction.Cancelled, "", err
	}
	return ans.Decision(), "", nil
}

func runWebCommand(args []string) int {
	fs := flag.NewFlagSet("web", flag.ContinueOnError)
	port := fs.Int("port", 0, "listen port (0 picks a free one)")
	noOpen := fs.Bool("no-open", false, "do not open a browser")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *port < 0 || *port > 65535 {
		fmt.Fprintln(os.Stderr, "konsolai web: invalid port")
		return 2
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
	mem := memory.NewGuard(st, nil)
	mem.SetIsolatedTimeout(profile.IsolatedTimeout())
	client := llm.New(profile.MainEndpoint(), profile.MainModelID())
	applyModelOptions(client, profile, profile.Roles.Main)
	if profile.Main().Context > 0 {
		client.PinContext(profile.Main().Context)
	}
	var askMu sync.Mutex
	var activeAsk interaction.Interactor
	setActiveAsk := func(ask interaction.Interactor) {
		askMu.Lock()
		activeAsk = ask
		askMu.Unlock()
	}
	remoteAsk := func(host string) (bool, error) {
		askMu.Lock()
		ask := activeAsk
		askMu.Unlock()
		return web.RemotePrompt(ask)(host)
	}
	rt := corestate.New(corestate.Options{RemotePrompt: remoteAsk, RemoteInteractive: func() bool { return true }})
	client.SetRuntime(rt)
	runner := app.NewRunner(app.RunnerOptions{
		Profile: profile, Config: configSvc, Client: client, Mem: mem,
		Runtime: rt, Out: io.Discard, Err: io.Discard, Version: version,
	})
	startTurn := func(ctx context.Context, req web.TurnRequest, sink event.Sink, ask interaction.Interactor) turn.Result {
		// One turn is active per process, so the shared runner is safe to reuse:
		// the per-turn sink and question seam are attached immediately before
		// the run. The question answers go through the shared interaction.Policy.
		runner.Sink = sink
		setActiveAsk(ask)
		defer setActiveAsk(nil)
		runner.OpenConfirm = func(bool) (agent.Confirmer, func(), error) {
			return webConfirmer{ctx: ctx, ask: ask}, func() {}, nil
		}
		cwd, _ := os.Getwd()
		return runner.RunTurn(ctx, turn.Request{Text: req.Text, Intent: req.Intent, Cwd: cwd, Plain: true})
	}
	models := []web.Model{{
		Name:   "main",
		Model:  profile.MainModelID(),
		Remote: config.URLIsRemote(profile.MainEndpoint()),
		Status: "checking",
	}}
	approval := strings.TrimSpace(profile.Agent.Approve)
	if approval == "" {
		approval = "ask"
	}
	_, err = web.Serve(ctx, web.RunOptions{
		Options: web.Options{
			Sessions:  svc,
			CWD:       filepath.Clean(cwd),
			Profile:   profile.Name,
			Version:   version,
			History:   history,
			Approval:  approval,
			Models:    models,
			Port:      *port,
			StartTurn: startTurn,
		},
		NoOpen: *noOpen,
	}, func(url string) { fmt.Println(url) })
	if err != nil {
		fmt.Fprintln(os.Stderr, "konsolai web:", err)
		return 1
	}
	return 0
}
