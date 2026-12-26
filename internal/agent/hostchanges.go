package agent

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/snapshot"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// runAction runs the action. A command outside the sandbox writes to the project
// itself, so the project is compared before and after it, and its changes are
// recorded like those of a file tool, also when it failed or was stopped.
func (cfg Config) runAction(ctx context.Context, rec Recorder, state *runState, action tools.Action) (tools.Result, []sandbox.Change, error) {
	where, ok := action.(interface{ Ran() tools.ShellRun })
	if !ok || cfg.Guard == nil || action.Kind() == tools.ReadOnly || where.Ran().Place != tools.OnHost {
		r, err := action.Run(ctx)
		return r, nil, err
	}
	before := snapshot.Take(ctx, cfg.Guard.Root())
	r, err := action.Run(ctx)
	changed, note := cfg.recordHost(context.WithoutCancel(ctx), rec, state, before)
	if note != "" && err == nil {
		r.Output = strings.TrimRight(r.Output, "\n") + "\nnote: " + note
	}
	return r, changed, err
}

// recordHost records what a command outside the sandbox changed in the project.
// note names what could not be recorded; the user reads it too.
func (cfg Config) recordHost(ctx context.Context, rec Recorder, state *runState, before *snapshot.State) (recorded []sandbox.Change, note string) {
	c := before.Compare(ctx)
	waiting := cfg.waitingPaths(ctx)
	for _, ch := range c.List {
		if err := rec.FileChange(ctx, changeOf(ch)); err != nil {
			c.Missed = append(c.Missed, ch.Path)
			continue
		}
		recorded = append(recorded, ch)
		cfg.noteChange(changeOf(ch))
	}
	for _, p := range append(pathsOf(recorded), c.Missed...) {
		state.kept[safety.ResolvePhysical(filepath.Join(cfg.Guard.Root(), p))] = p
		// The version that waits in the sandbox stays: the last question says
		// that the project's file is another one.
		if !below(waiting, p) {
			cfg.syncBox(p)
		}
	}
	if len(recorded)+len(c.Missed) > 0 {
		clear(state.shellOK)
	}
	switch {
	case c.Unknown != "":
		note = "this command ran outside the sandbox, and " + c.Unknown + ". /undo does not cover what it changed"
	case len(c.Missed) > 0:
		note = "this command changed files that /undo does not cover: " + missedNames(c.Missed)
	default:
		return recorded, ""
	}
	sinkWarnLine(cfg, "· "+note)
	return recorded, note
}

func (cfg Config) waitingPaths(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	if c, err := cfg.Box.Changes(ctx); err == nil {
		for _, w := range c.List {
			out[w.Path] = true
		}
	}
	return out
}

// below reports that paths holds p or a folder above it.
func below(paths map[string]bool, p string) bool {
	for ; p != "."; p = path.Dir(p) {
		if paths[p] {
			return true
		}
	}
	return false
}

func pathsOf(list []sandbox.Change) []string {
	var out []string
	for _, c := range list {
		out = append(out, c.Path)
	}
	return out
}

func missedNames(paths []string) string {
	const most = 8
	var names []string
	for i, p := range paths {
		if i == most {
			return strings.Join(names, ", ") + fmt.Sprintf(" and %d more", len(paths)-most)
		}
		names = append(names, sandbox.ShownName(p))
	}
	return strings.Join(names, ", ")
}
