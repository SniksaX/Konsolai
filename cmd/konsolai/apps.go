package main

import (
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/pictures"
)

// processApps are the apps that the user starts from the REPL or the page. Each
// has a process group of its own, so neither Ctrl+C nor a closed terminal
// reaches it: every way out of Konsolai has to end them.
var processApps = apps.New()

// exitNow leaves without the deferred calls, for a user who does not wait.
func exitNow(code int) {
	processApps.Close(time.Second)
	pictures.EndProcess()
	os.Exit(code)
}

// exitOnHangup ends the apps when the terminal is closed. With nohup Konsolai
// goes on.
func exitOnHangup() {
	if signal.Ignored(syscall.SIGHUP) {
		return
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGHUP)
	go func() {
		<-ch
		exitNow(128 + int(syscall.SIGHUP))
	}()
}
