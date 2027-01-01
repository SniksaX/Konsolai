package commands

import (
	"context"
	"strconv"
	"strings"

	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// rememberData/forgetData/pruneData are the neutral data path for the memory
// commands. An installed Env hook keeps its historical terminal path and is
// wrapped in an empty result with its exit code.
func rememberData(ctx context.Context, env *Env, args []string) (result.Result, error) {
	if env.Remember != nil {
		return result.Result{ExitCode: env.Remember(ctx, args)}, nil
	}
	scope := "user"
	if len(args) > 0 && args[0] == "--project" {
		scope = "project"
		args = args[1:]
	}
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		return result.Result{Items: []result.Item{result.Error{Text: `usage: /remember [--project] "<fact>"`}}, ExitCode: 2}, nil
	}
	s := env.Mem.Service()
	if s == nil {
		return result.Result{Items: []result.Item{result.Error{Text: "memory is not configured (see ~/.config/konsolai/config.yaml)"}}, ExitCode: 1}, nil
	}
	fact := args[0]
	var err error
	if scope == "project" {
		pid := projectIDOf(ctx, env)
		if pid == nil {
			return result.Result{Items: []result.Item{result.Error{Text: "konsolai: no git project here"}}, ExitCode: 1}, nil
		}
		_, err = s.AddProjectFact(ctx, *pid, fact, nil)
	} else {
		_, err = s.AddUserFact(ctx, env.Profile.Name, fact, "explicit")
	}
	if err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: "konsolai: " + err.Error()}}, ExitCode: 1}, nil
	}
	return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: "remembered"}}}, nil
}

func forgetData(ctx context.Context, env *Env, args []string) (result.Result, error) {
	if env.Forget != nil {
		return result.Result{ExitCode: env.Forget(ctx, args)}, nil
	}
	if len(args) != 2 || (args[0] != "user" && args[0] != "project") {
		return result.Result{Items: []result.Item{result.Error{Text: "usage: /forget user|project <id>"}}, ExitCode: 2}, nil
	}
	id, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil || id < 1 {
		return result.Result{Items: []result.Item{result.Error{Text: "usage: /forget user|project <id>"}}, ExitCode: 2}, nil
	}
	s := env.Mem.Service()
	if s == nil {
		return result.Result{Items: []result.Item{result.Error{Text: "memory is not configured (see ~/.config/konsolai/config.yaml)"}}, ExitCode: 1}, nil
	}
	if err := s.DeleteFact(ctx, args[0], id); err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: "konsolai: " + err.Error()}}, ExitCode: 1}, nil
	}
	return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: "forgotten"}}}, nil
}

func pruneData(ctx context.Context, env *Env, _ []string) (result.Result, error) {
	if env.Prune != nil {
		return result.Result{ExitCode: env.Prune(ctx)}, nil
	}
	s := env.Mem.Service()
	if s == nil {
		return result.Result{Items: []result.Item{result.Error{Text: "memory is not configured (see ~/.config/konsolai/config.yaml)"}}, ExitCode: 1}, nil
	}
	days := env.Profile.Memory.RetentionDays
	if days < 1 {
		days = 30
	}
	if err := turn.Prune(ctx, s, days); err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: "konsolai: " + err.Error()}}, ExitCode: 1}, nil
	}
	return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: "pruned"}}}, nil
}
