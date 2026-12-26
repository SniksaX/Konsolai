package apps

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/testsupport/grow"
)

func TestTheLimitStopsAnApp(t *testing.T) {
	for _, systemd := range []bool{true, false} {
		t.Run(map[bool]string{true: "systemd", false: "processes"}[systemd], func(t *testing.T) {
			m, root := newManager(t)
			m.Limits = limits.New(limits.Options{Max: 80 << 20, NoSystemd: !systemd})
			if m.Limits.Systemd() != systemd {
				t.Skip("no systemd for the user here")
			}
			shortWait(m, 100*time.Millisecond)
			told := make(chan App, 2)
			m.OnLimit(func(a App) { told <- a })
			grow.Copy(t, root)
			s := spec(root, "sleep 0.5; GROW_MB=200 ./grow; echo after", 0)
			a, err := m.Start(context.Background(), s)
			if err != nil || a.State != Running {
				t.Fatalf("got %+v, %v", a, err)
			}
			if _, ok := m.Again(a.ID); ok {
				t.Error("a running app can start again")
			}
			select {
			case a = <-told:
			case <-time.After(20 * time.Second):
				t.Fatal("it was not stopped")
			}
			if a.State != Ended || a.Stop == nil || *a.ExitCode != 137 || !strings.HasPrefix(a.Reason, "Stopped at 80 MB of memory after ") || !strings.HasPrefix(a.StoppedText(), "your app was stopped at 80 MB") {
				t.Errorf("got %+v", a)
			}
			if out, _, _ := m.Output(a.ID); out != "" {
				t.Errorf("it went on: %q", out)
			}
			if again, ok := m.Again(a.ID); !ok || again.Command != s.Command || again.Project != root {
				t.Errorf("again %+v %v", again, ok)
			}

			// At once: the caller of Start reads it, and nobody else is told.
			a, err = m.Start(context.Background(), spec(root, "GROW_MB=200 ./grow", 0))
			for until := time.Now().Add(20 * time.Second); err == nil && a.State != Ended && time.Now().Before(until); time.Sleep(10 * time.Millisecond) {
				a, _ = m.Of(root)
			}
			if err != nil || a.Reason == "" {
				t.Errorf("got %+v, %v", a, err)
			}
		})
	}
}

func TestAnAppEndsWithoutAReason(t *testing.T) {
	m, root := newManager(t)
	told := false
	m.OnLimit(func(App) { told = true })
	a, err := m.Start(context.Background(), spec(root, "exit 137", 0))
	if err != nil || a.Reason != "" || a.StoppedText() != "" || told {
		t.Errorf("got %+v, %v, told %v", a, err, told)
	}
}

func TestNoRoomForAnApp(t *testing.T) {
	m, root := newManager(t)
	m.Limits = limits.New(limits.Options{NoSystemd: true, Free: func() int64 { return 600 << 20 }})
	var room *limits.NoRoom
	if _, err := m.Start(context.Background(), spec(root, "sleep 60", 0)); !errors.As(err, &room) || !room.App || len(m.List()) != 0 {
		t.Errorf("%v, apps %+v", err, m.List())
	}
}
