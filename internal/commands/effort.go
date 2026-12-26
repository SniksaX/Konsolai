package commands

import (
	"context"
	"fmt"

	"github.com/SniksaX/Konsolai/internal/turn"
)

// effortUsage and setEffortUsage are the usage lines of /effort and /set effort.
const (
	effortUsage    = "usage: /effort [low|medium|max]"
	setEffortUsage = "usage: /set effort low|medium|max"
)

// setEffort serves /set effort: the session's effort preset (v0.9.0), kept
// in memory. Without a value it shows the current one.
func setEffort(env *Env, args []string) int {
	r := envRunner(env)
	if len(args) == 0 {
		fmt.Fprintf(env.out(), "effort = %s (this session)\n", r.SessionEffort())
		return 0
	}
	if len(args) != 1 || r == nil {
		fmt.Fprintln(env.errw(), setEffortUsage)
		return 2
	}
	if err := r.SetSessionEffort(args[0]); err != nil {
		fmt.Fprintln(env.errw(), setEffortUsage)
		return 2
	}
	fmt.Fprintf(env.out(), "effort = %s (this session)\n", r.SessionEffort())
	return 0
}

// runEffort serves /effort: the preset of the next turn only. Without a value
// it shows the session's and the next turn's.
func runEffort(_ context.Context, env *Env, args []string) int {
	r := envRunner(env)
	if len(args) == 0 {
		line := fmt.Sprintf("effort %s (session)", r.SessionEffort())
		if next := r.NextEffort(); next != "" {
			line += ", next turn " + next
		}
		fmt.Fprintln(env.out(), line)
		return 0
	}
	if len(args) != 1 || r == nil {
		fmt.Fprintln(env.errw(), effortUsage)
		return 2
	}
	if err := r.SetNextEffort(args[0]); err != nil {
		fmt.Fprintln(env.errw(), effortUsage)
		return 2
	}
	fmt.Fprintf(env.out(), "next turn: %s\n", r.NextEffort())
	return 0
}

func envRunner(env *Env) *turn.Runner {
	if env == nil {
		return nil
	}
	return env.Runner
}

// effortTree completes /effort with the three presets.
func effortTree(*Env) []Choice {
	return []Choice{
		{Value: "low", Description: "main model, no thinking, fewer steps, no sub-agents", Terminal: true},
		{Value: "medium", Description: "the default behaviour", Terminal: true},
		{Value: "max", Description: "thinking on, twice the steps, larger sub-agent budget", Terminal: true},
	}
}
