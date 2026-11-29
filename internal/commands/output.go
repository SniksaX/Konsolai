package commands

import (
	"context"
	"strings"

	"github.com/SniksaX/Konsolai/internal/result"
)

func runOutput(ctx context.Context, env *Env, args []string) int {
	res, err := outputData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

// outputData is the typed data path for /output: the captured shell output as
// one Text item, with the historical usage and missing-output errors.
func outputData(ctx context.Context, env *Env, args []string) (result.Result, error) {
	if len(args) > 1 {
		return result.Result{Items: []result.Item{result.Error{Text: "usage: /output [n]"}}, ExitCode: 2}, nil
	}
	n := 1
	if len(args) == 1 {
		var msg string
		n, msg = parseN(args, 1, 5)
		if msg != "" {
			return result.Result{Items: []result.Item{result.Error{Text: "usage: /output [n]"}}, ExitCode: 2}, nil
		}
	}
	idx := n - 1
	var out string
	found := false
	if env.Runner != nil {
		if s, ok := env.Runner.ShellOutput(idx); ok {
			out, found = s, true
		}
	}
	if !found && env.Mem != nil && env.Mem.Service() != nil && env.Profile.Name != "" {
		outs, err := env.Mem.Service().RecentShellOutputs(ctx, env.Profile.Name, idx+1)
		if err == nil && idx < len(outs) {
			out, found = outs[idx], true
		}
	}
	if !found {
		return result.Result{Items: []result.Item{result.Error{Text: "no shell output"}}, ExitCode: 1}, nil
	}
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return result.Result{Items: []result.Item{result.Text{Text: out}}}, nil
}
