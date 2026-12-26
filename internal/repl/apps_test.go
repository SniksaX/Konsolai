package repl

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/tools"
)

func TestLimitNote(t *testing.T) {
	got := limitNote(apps.App{Reason: "Stopped at 7.0 GB of memory after 48 s. Your computer was protected."})
	if want := `your app was stopped at 7.0 GB of memory after 48 s. Your computer was protected. "/apps start" starts it again`; got != want {
		t.Errorf("%q", got)
	}
}

// The hint names the command until that app runs.
func TestStartHint(t *testing.T) {
	if got := startHint(nil, nil); got != "" {
		t.Errorf("without a command: %q", got)
	}
	start := &tools.StartCommand{Command: "echo http://localhost:1; sleep 60", Port: 0}
	if got := startHint(start, nil); got != "to start it: "+start.Command {
		t.Errorf("%q", got)
	}
	m := apps.New()
	t.Cleanup(func() { m.Close(time.Second) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_, _ = m.Start(ctx, apps.Spec{Project: t.TempDir(), Folder: ".", Command: start.Command, Env: os.Environ()})
	}()
	for until := time.Now().Add(5 * time.Second); len(m.List()) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("the app does not run")
		}
	}
	if got := startHint(start, m); got != "" {
		t.Errorf("while it runs: %q", got)
	}
}
