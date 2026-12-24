package agent

import (
	"context"
	"strings"

	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// commandRun is one command of a try-first turn, for the question at its end.
// It comes from what Konsolai ran, never from what the model wrote about it.
type commandRun struct {
	cmd  string
	run  tools.ShellRun
	exit int
	// output holds the last lines.
	output string
	// mark is the state of the waiting files after the command.
	mark string
	// check says that the exit code can say something about the code.
	check bool
}

// maxRuns bounds the list. The first ones say the least about the result.
const maxRuns = 200

// noteRun remembers a command and returns the changed files it leaves.
func (cfg Config) noteRun(ctx context.Context, state *runState, action tools.Action, r tools.Result) {
	where, ok := action.(interface{ Ran() tools.ShellRun })
	if !cfg.TryFirst || !ok || r.ExitCode == nil {
		return
	}
	cmd, _ := commandOf(action)
	run := commandRun{cmd: cmd, run: where.Ran(), exit: *r.ExitCode, output: lastLines(r.Output), check: safety.IsCheck(cmd)}
	if action.Kind() != tools.ReadOnly {
		state.acted = true
	}
	run.mark = cfg.waitingMark(ctx)
	state.runs = append(state.runs, run)
	if len(state.runs) > maxRuns {
		state.runs = state.runs[len(state.runs)-maxRuns:]
	}
}

func (cfg Config) waitingMark(ctx context.Context) string {
	c, err := cfg.Box.Changes(ctx)
	if err != nil {
		return ""
	}
	return c.Mark
}

const (
	evidenceLines = 8
	evidenceWidth = 200
)

// lastLines keeps the end of an output, short enough for a question.
func lastLines(output string) string {
	lines := strings.Split(strings.TrimRight(output, "\n\r\t "), "\n")
	var out []string
	for i := len(lines) - 1; i >= 0 && len(out) < evidenceLines; i-- {
		line := strings.TrimRight(lines[i], "\r\t ")
		if line == "" {
			continue
		}
		if r := []rune(line); len(r) > evidenceWidth {
			line = string(r[:evidenceWidth]) + " ..."
		}
		out = append([]string{line}, out...)
	}
	return strings.Join(out, "\n")
}

// oneLine shows a command so that it cannot look like a line of Konsolai.
func oneLine(cmd string) string {
	line := sandbox.VisibleName(strings.TrimSpace(cmd))
	if r := []rune(line); len(r) > evidenceWidth {
		line = string(r[:evidenceWidth]) + " ..."
	}
	return line
}

func sameCommand(a, b string) bool {
	return strings.Join(strings.Fields(a), " ") == strings.Join(strings.Fields(b), " ")
}

// turnCheck picks the command that is run again: the one the model named, when
// it did run and checks something, or else the last check of the turn.
func turnCheck(runs []commandRun, named string) (commandRun, bool) {
	var last commandRun
	found := false
	for i := len(runs) - 1; i >= 0; i-- {
		if !runs[i].check {
			continue
		}
		if named != "" && sameCommand(runs[i].cmd, named) {
			return runs[i], true
		}
		if !found {
			last, found = runs[i], true
		}
	}
	return last, found
}

// lastRuns keeps the last run of each command, failed ones first.
func lastRuns(runs []commandRun, sandboxed bool) []commandRun {
	var failed, passed []commandRun
	seen := map[string]bool{}
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		key := r.run.Place + "\x00" + strings.Join(strings.Fields(r.cmd), " ")
		if seen[key] || (r.run.Place == tools.InSandbox) != sandboxed {
			continue
		}
		seen[key] = true
		if r.exit != 0 {
			failed = append([]commandRun{r}, failed...)
		} else {
			passed = append([]commandRun{r}, passed...)
		}
	}
	return append(failed, passed...)
}
