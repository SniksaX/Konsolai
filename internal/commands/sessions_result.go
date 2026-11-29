package commands

import (
	"context"

	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/result"
)

// newData is the neutral data path for /new: the close side effects happen
// here, the one feedback line becomes a notice.
func newData(ctx context.Context, env *Env, _ []string) (result.Result, error) {
	if env.InRepl {
		if env.OnNewSession != nil {
			env.OnNewSession()
		}
		return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: "next request starts a new session"}}}, nil
	}
	if env.CloseAll != nil {
		if err := env.CloseAll(ctx); err != nil {
			return result.Result{Items: []result.Item{result.Error{Text: "konsolai: " + err.Error()}}, ExitCode: 1}, nil
		}
	} else if env.Mem != nil {
		if s := env.Mem.Service(); s != nil {
			pid := projectIDOf(ctx, env)
			if _, err := s.CloseSessions(ctx, env.Profile.Name, pid, env.Cwd); err != nil {
				return result.Result{Items: []result.Item{result.Error{Text: "konsolai: " + err.Error()}}, ExitCode: 1}, nil
			}
		}
	}
	_ = memory.ClearLast()
	return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: "next request starts a new session"}}}, nil
}
