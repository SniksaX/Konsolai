package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/result"
)

// runRemember, runForget and runPrune are the compatibility wrappers for the
// legacy Run fields; the data paths live in memory_result.go.
func runRemember(ctx context.Context, env *Env, args []string) int {
	res, err := rememberData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

func runFacts(ctx context.Context, env *Env, args []string) int {
	res, err := factsData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

// factsData is the typed data path for /facts: the same headers and numbered
// rows as Text items, the offline refusal as an Error item.
func factsData(ctx context.Context, env *Env, _ []string) (result.Result, error) {
	if env == nil || env.Mem == nil || env.Mem.Service() == nil {
		return result.Result{Items: []result.Item{result.Error{Text: "memory is not configured (see ~/.config/konsolai/config.yaml)"}}, ExitCode: 1}, nil
	}
	s := env.Mem.Service()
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
	res, err := forgetData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

func runPrune(ctx context.Context, env *Env, _ []string) int {
	res, err := pruneData(ctx, env, nil)
	return renderCommandResult(env, res, err)
}

func runUndo(ctx context.Context, env *Env, _ []string) int {
	if env.Undo != nil {
		return env.Undo(ctx, env.Interactor)
	}
	fmt.Fprintln(env.errw(), "undo is unavailable")
	return 1
}
