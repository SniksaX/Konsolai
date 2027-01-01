package team

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/tools"
)

func startBench(t *testing.T, scripts map[string][]step) *bench {
	b := newBench(t, map[string]string{"index.html": "<h1>Hi</h1>", "app/names.py": "x = 1\n"}, scripts)
	m := apps.New()
	t.Cleanup(func() { m.Close(0) })
	b.opts.Tools.StartApps = true
	b.opts.Configure = func(m1 Member, cfg *agent.Config) {
		if m1.Name == leadName {
			cfg.Apps = m
		}
	}
	return b
}

// An app waits for the tasks that are open, and only the lead can start one.
func TestAppWaitsForTheTeam(t *testing.T) {
	b := startBench(t, map[string][]step{
		leadName: {agree("true", nil), give(order{"id": "one", "worker": "a", "goal": "Write."}), do(tools.StartAppName, obj{"command": "exit 0"}), joins("true")},
		"a":      {write("a.txt", "one\n"), done("Written.")},
	})
	b.run(card("a"))
	if text := strings.Join(b.model.results(leadName), "\n"); !strings.Contains(text, "The app has not started yet: it needs the changes") {
		t.Errorf("the lead saw %s", text)
	}
	if got := strings.Join(b.model.calls("a")[0].Tools, " "); strings.Contains(got, tools.StartAppName) {
		t.Errorf("the worker has %s", got)
	}
	if got := b.user.kinds(); got != "lead:keep_files lead:start_app" {
		t.Errorf("asked %s", got)
	}
}

// Text of a stranger closes the start like every other way out. The user still gets the
// button for the command that finish names.
func TestNoAppAfterStrangers(t *testing.T) {
	b := startBench(t, map[string][]step{
		leadName: {agree("", nil), do(tools.StartAppName, obj{"command": "sleep 60"}), do("finish", obj{"summary": "Done.", "start_command": "sleep 60"})},
	})
	var stats *agent.Stats
	before := b.opts.Configure
	b.opts.Configure = func(m Member, cfg *agent.Config) {
		before(m, cfg)
		if m.Name == leadName {
			stats = cfg.Stats
		}
	}
	team := b.start(card("a"))
	team.sawStranger(leadName)
	if err := team.Run(context.Background(), "Run the app.", nil); err != nil {
		t.Fatal(err)
	}
	if text := strings.Join(b.model.results(leadName), "\n"); !strings.Contains(text, "It cannot act outside in this run") {
		t.Errorf("the lead saw %s", text)
	}
	if stats.Start == nil || stats.Start.Command != "sleep 60" {
		t.Errorf("the button starts %+v", stats.Start)
	}
	for _, q := range b.user.asked {
		if q.Kind == interaction.StartApp {
			t.Error("the user was asked to start it")
		}
	}
}
