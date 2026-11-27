package commands

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/SniksaX/Konsolai/internal/result"
)

func runRemember(ctx context.Context, env *Env, args []string) int {
	if env.Remember != nil {
		return env.Remember(ctx, args)
	}
	scope := "user"
	if len(args) > 0 && args[0] == "--project" {
		scope = "project"
		args = args[1:]
	}
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		fmt.Fprintln(env.errw(), "usage: /remember [--project] \"<fact>\"")
		return 2
	}
	s := env.Mem.Store()
	if s == nil {
		fmt.Fprintln(env.errw(), "memory is not configured (see ~/.config/konsolai/config.yaml)")
		return 1
	}
	fact := args[0]
	var err error
	if scope == "project" {
		pid := projectIDOf(ctx, env)
		if pid == nil {
			fmt.Fprintln(env.errw(), "konsolai: no git project here")
			return 1
		}
		_, err = s.AddProjectFact(ctx, *pid, fact, nil)
	} else {
		_, err = s.AddUserFact(ctx, env.Profile.Name, fact, "explicit")
	}
	if err != nil {
		fmt.Fprintln(env.errw(), "konsolai:", err)
		return 1
	}
	fmt.Fprintln(env.out(), "remembered")
	return 0
}

func runFacts(ctx context.Context, env *Env, args []string) int {
	res, err := factsData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

// factsData is the typed data path for /facts: the same headers and numbered
// rows as Text items, the offline refusal as an Error item.
func factsData(ctx context.Context, env *Env, _ []string) (result.Result, error) {
	if env == nil || env.Mem == nil || env.Mem.Store() == nil {
		return result.Result{Items: []result.Item{result.Error{Text: "memory is not configured (see ~/.config/konsolai/config.yaml)"}}, ExitCode: 1}, nil
	}
	s := env.Mem.Store()
	user, proj, err := s.ListFacts(ctx, env.Profile.Name, projectIDOf(ctx, env))
	if err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: "konsolai: " + err.Error()}}, ExitCode: 1}, nil
	}
	if len(user) == 0 && len(proj) == 0 {
		return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: "no facts"}}}, nil
	}
	var b strings.Builder
	if len(user) > 0 {
		b.WriteString("User facts:\n")
		for _, f := range user {
			fmt.Fprintf(&b, "  [%d] %s\n", f.ID, f.Fact)
		}
	}
	if len(proj) > 0 {
		b.WriteString("Project facts:\n")
		for _, f := range proj {
			fmt.Fprintf(&b, "  [%d] %s\n", f.ID, f.Fact)
		}
	}
	return result.Result{Items: []result.Item{result.Text{Text: b.String()}}}, nil
}

func runForget(ctx context.Context, env *Env, args []string) int {
	if env.Forget != nil {
		return env.Forget(ctx, args)
	}
	if len(args) != 2 || (args[0] != "user" && args[0] != "project") {
		fmt.Fprintln(env.errw(), "usage: /forget user|project <id>")
		return 2
	}
	id, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil || id < 1 {
		fmt.Fprintln(env.errw(), "usage: /forget user|project <id>")
		return 2
	}
	s := env.Mem.Store()
	if s == nil {
		fmt.Fprintln(env.errw(), "memory is not configured (see ~/.config/konsolai/config.yaml)")
		return 1
	}
	if err := s.DeleteFact(ctx, args[0], id); err != nil {
		fmt.Fprintln(env.errw(), "konsolai:", err)
		return 1
	}
	fmt.Fprintln(env.out(), "forgotten")
	return 0
}

func runPrune(ctx context.Context, env *Env, _ []string) int {
	if env.Prune != nil {
		return env.Prune(ctx)
	}
	s := env.Mem.Store()
	if s == nil {
		fmt.Fprintln(env.errw(), "memory is not configured (see ~/.config/konsolai/config.yaml)")
		return 1
	}
	days := env.Profile.Memory.RetentionDays
	if days < 1 {
		days = 30
	}
	if err := s.PruneIfDue(ctx, days); err != nil {
		fmt.Fprintln(env.errw(), "konsolai:", err)
		return 1
	}
	fmt.Fprintln(env.out(), "pruned")
	return 0
}

func runUndo(ctx context.Context, env *Env, _ []string) int {
	if env.Undo != nil {
		return env.Undo(ctx, env.Interactor)
	}
	fmt.Fprintln(env.errw(), "undo is unavailable")
	return 1
}
