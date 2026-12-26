package commands

import (
	"context"
	"fmt"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/ui"
)

const appsUsage = "usage: /apps [stop|start [id]]"

// appsData lists the apps that a turn started, and "/apps stop [id]" ends one:
// the one of this project when no id is given. "/apps start [id]" starts one that
// ended again, after the usual question.
func appsData(ctx context.Context, env *Env, args []string) (result.Result, error) {
	say := func(text string) (result.Result, error) {
		return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: text}}}, nil
	}
	fail := func(text string, code int) (result.Result, error) {
		return result.Result{Items: []result.Item{result.Error{Text: text}}, ExitCode: code}, nil
	}
	if len(args) > 2 || len(args) > 0 && args[0] != "stop" && args[0] != "start" {
		return fail(appsUsage, 2)
	}
	var running *apps.Manager
	if env != nil {
		running = env.Apps
	}
	if len(args) == 0 {
		list := running.List()
		if len(list) == 0 {
			return say("no app runs")
		}
		return result.Result{Items: []result.Item{appsTable(list)}}, nil
	}
	app, ok := apps.App{}, false
	if len(args) == 2 {
		for _, a := range running.List() {
			if a.ID == args[1] {
				app, ok = a, true
			}
		}
	} else if env != nil {
		app, ok = running.Of(projectRoot(env.Cwd))
	}
	if args[0] == "start" {
		switch {
		case !ok && len(args) == 2:
			return fail("no app has this id; /apps lists them", 1)
		case !ok:
			return fail("no app of this project ended", 1)
		case app.State != apps.Ended:
			return fail("the app still runs: "+app.Command, 1)
		case env.Runner == nil:
			return fail("start it again from the terminal, or with the button on the page", 1)
		}
		return result.Result{ExitCode: startAgain(ctx, env, app)}, nil
	}
	if !ok || !running.Stop(app.ID) {
		if len(args) == 2 {
			return fail("no app has this id; /apps lists them", 1)
		}
		return fail("no app of this project runs", 1)
	}
	if app.State == apps.Ended {
		return say("the app had ended already: " + app.Command)
	}
	return say("stopped: " + app.Command)
}

// startAgain is a turn without the model: it asks, and starts the app after a
// yes.
func startAgain(ctx context.Context, env *Env, app apps.App) int {
	session := app.SessionID
	if env.CurrentSession != nil && env.CurrentSession() != "" {
		session = env.CurrentSession()
	}
	ctx, cancel := ui.InterruptContext(ctx)
	defer cancel()
	res := env.Runner.RunTurn(ctx, turn.Request{StartApp: true, StartAgain: app.ID, SessionID: session, Cwd: app.Project, KeepOpen: true, Yes: env.Yes, Attended: true})
	if res.Reason != "" {
		fmt.Fprintln(env.errw(), "konsolai:", res.Reason)
	}
	return res.ExitCode
}

func appsTable(list []apps.App) result.Table {
	table := result.Table{Columns: []result.Column{{Header: "ID"}, {Header: "PROJECT"}, {Header: "STATE"}, {Header: "ADDRESS"}, {Header: "COMMAND"}}}
	for _, a := range list {
		state, address := a.State, a.URL
		if a.ExitCode != nil {
			state = fmt.Sprintf("ended, exit %d", *a.ExitCode)
		}
		if a.Stop != nil {
			state = "stopped at the memory limit"
		}
		if address == "" {
			address = "-"
		}
		table.Rows = append(table.Rows, []result.Cell{{Text: a.ID}, {Text: sandbox.VisibleName(a.Name)}, {Text: state}, {Text: address}, {Text: clipTask(a.Command)}})
	}
	return table
}

func appsTree(env *Env) []Choice {
	stop := Choice{Value: "stop", Description: "stop the app of this project", Terminal: true}
	start := Choice{Value: "start", Description: "start the app of this project again", Terminal: true}
	if env != nil {
		for _, a := range env.Apps.List() {
			c := Choice{Value: a.ID, Description: sandbox.VisibleName(a.Name) + ": " + clipTask(a.Command), Terminal: true}
			stop.Next = append(stop.Next, c)
			if a.State == apps.Ended {
				start.Next = append(start.Next, c)
			}
		}
	}
	if len(start.Next) > 0 {
		return []Choice{stop, start}
	}
	return []Choice{stop}
}

// projectRoot is the root folder as a turn in cwd names it.
func projectRoot(cwd string) string {
	root := repo.Root(cwd)
	if g, err := safety.NewAt(root, cwd); err == nil {
		return g.Root()
	}
	return root
}
