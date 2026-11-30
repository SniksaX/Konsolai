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
// nonInteractiveConfirmer refuses every question: the browser cannot answer
// until the approval step lands, and nothing may be auto-approved.
type nonInteractiveConfirmer struct{}

func (nonInteractiveConfirmer) Confirm(string, string) (interaction.Decision, string, error) {
	return interaction.Reject, "", nil
}

func (nonInteractiveConfirmer) ConfirmForced(string, string) (interaction.Decision, string, error) {
	return interaction.Reject, "", nil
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
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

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
	rt := corestate.New(corestate.Options{RemoteInteractive: func() bool { return false }})
	client.SetRuntime(rt)
	runner := app.NewRunner(app.RunnerOptions{
		Profile: profile, Config: configSvc, Client: client, Mem: mem,
		Runtime: rt, Out: io.Discard, Err: io.Discard, Version: version,
		OpenConfirm: func(bool) (agent.Confirmer, func(), error) {
			return nonInteractiveConfirmer{}, func() {}, nil
		},
	})
	startTurn := func(ctx context.Context, req web.TurnRequest, sink event.Sink) turn.Result {
		// One turn is active per process, so the shared runner is safe to reuse:
		// the per-turn sink is attached immediately before the run.
		runner.Sink = sink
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
