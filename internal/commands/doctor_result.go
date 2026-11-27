package commands

import (
	"context"

	"github.com/SniksaX/Konsolai/internal/result"
)

// doctorData is the neutral data path for /doctor: one status check per line
// and exit 1 when any check fails. The legacy runDoctor renders it.
func doctorData(ctx context.Context, env *Env, _ []string) (result.Result, error) {
	if env == nil {
		return result.Result{ExitCode: 1}, nil
	}
	checks := doctorChecks(ctx, env)
	out := make([]result.Check, 0, len(checks))
	fail := 0
	for _, c := range checks {
		level := result.LevelOK
		switch c.mark {
		case "!":
			level = result.LevelWarn
		case "✗":
			level = result.LevelFail
		}
		out = append(out, result.Check{Level: level, Label: c.name, Detail: c.detail, Fix: c.fix})
		if c.mark == "✗" {
			fail++
		}
	}
	res := result.Result{Items: []result.Item{result.Status{Checks: out}}}
	if fail > 0 {
		res.ExitCode = 1
	}
	return res, nil
}
