package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/SniksaX/Konsolai/internal/config"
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
	prof, err := config.Load(config.ResolveConfigPath(""))
	if err != nil {
		fmt.Fprintln(os.Stderr, "konsolai web:", err)
		return 1
	}
	profile, err := prof.Resolve("")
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
			Sessions: svc,
			CWD:      filepath.Clean(cwd),
			Profile:  profile.Name,
			Version:  version,
			History:  history,
			Approval: approval,
			Models:   models,
			Port:     *port,
		},
		NoOpen: *noOpen,
	}, func(url string) { fmt.Println(url) })
	if err != nil {
		fmt.Fprintln(os.Stderr, "konsolai web:", err)
		return 1
	}
	return 0
}
