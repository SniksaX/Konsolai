// designproof shows the proof of docs/design/app-picker.md: it starts an app as
// start_app does, and the real web server of Konsolai with a page that shows it.
//
//	go run ./cmd/designproof -dir my-app -cmd "npm run dev" -port 5173
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/web"
)

func main() {
	dir := flag.String("dir", ".", "the folder of the project")
	command := flag.String("cmd", "", "the command that starts the app")
	port := flag.Int("port", 0, "the port it answers on")
	flag.Parse()
	if err := run(*dir, *command, *port); err != nil {
		fmt.Fprintln(os.Stderr, "designproof:", err)
		os.Exit(1)
	}
}

func run(dir, command string, port int) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	root, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	m := apps.New()
	defer m.Close(apps.StopGrace)
	app, err := m.Start(ctx, apps.Spec{SessionID: "proof", Project: root, Folder: ".", Command: command, Port: port, Env: os.Environ()})
	if err != nil {
		return err
	}
	if app.URL == "" {
		out, _, _ := m.Output(app.ID)
		return fmt.Errorf("the app does not answer:\n%s", out)
	}
	web.ShowDesignProof()
	_, err = web.Serve(ctx, web.RunOptions{NoOpen: true, Options: web.Options{CWD: root, Profile: "proof", Version: "proof", History: "not-saved", Apps: m}},
		func(line string) {
			fmt.Println("app:", app.URL)
			fmt.Println("open first:", line)
			fmt.Println("then the path: /design/" + app.ID)
		})
	return err
}
