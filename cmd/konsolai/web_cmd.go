package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/web"
)

// runWebCommand serves the local web UI. It is the "web" subcommand and is
// handled before the normal request parser because "web" is not a request.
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
	startTurn := app.WebStarter(app.WebStarterOptions{
		Profile: profile, Config: configSvc, Client: client, Mem: mem,
		Runtime: rt, Version: version, CWD: filepath.Clean(cwd), SetAsk: setActiveAsk,
	})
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
	_, err = web.Serve(ctx, web.RunOptions{
		Options: web.Options{
			Sessions:    svc,
			CWD:         filepath.Clean(cwd),
			Profile:     profile.Name,
			Version:     version,
			History:     history,
			Approval:    approval,
			Models:      models,
			StatusProbe: statusProbe,
			Port:        *port,
			StartTurn:   startTurn,
		},
		NoOpen: *noOpen,
	}, func(url string) { fmt.Println(url) })
	if err != nil {
		fmt.Fprintln(os.Stderr, "konsolai web:", err)
		return 1
	}
	return 0
}
