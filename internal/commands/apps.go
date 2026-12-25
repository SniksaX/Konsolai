package commands

import (
	"context"
	"fmt"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

const appsUsage = "usage: /apps [stop [id]]"

// appsData lists the apps that a turn started, and "/apps stop [id]" ends one:
// the one of this project when no id is given.
func appsData(_ context.Context, env *Env, args []string) (result.Result, error) {
	say := func(text string) (result.Result, error) {
		return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: text}}}, nil
	}
	fail := func(text string, code int) (result.Result, error) {
		return result.Result{Items: []result.Item{result.Error{Text: text}}, ExitCode: code}, nil
	}
	if len(args) > 2 || len(args) > 0 && args[0] != "stop" {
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

func appsTable(list []apps.App) result.Table {
	table := result.Table{Columns: []result.Column{{Header: "ID"}, {Header: "PROJECT"}, {Header: "STATE"}, {Header: "ADDRESS"}, {Header: "COMMAND"}}}
	for _, a := range list {
		state, address := a.State, a.URL
		if a.ExitCode != nil {
			state = fmt.Sprintf("ended, exit %d", *a.ExitCode)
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
	if env != nil {
		for _, a := range env.Apps.List() {
			stop.Next = append(stop.Next, Choice{Value: a.ID, Description: sandbox.VisibleName(a.Name) + ": " + clipTask(a.Command), Terminal: true})
		}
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
