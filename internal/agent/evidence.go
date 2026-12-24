package agent

import (
	"context"
	"fmt"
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
	// folder is shown when it is not the one the user started in.
	folder string
	// output holds the last lines.
	output string
	// mark is the state of the waiting files after the command.
	mark string
	// check says that the exit code shows whether something passed, and unclear
	// that something ran that the exit code says nothing about.
	check, unclear bool
	// noTests says that it executed no test, toFile that its output went to a
	// file.
	noTests, toFile bool
}

// unclearExit is what is said about a check whose failure can stay hidden.
const unclearExit = "the exit code does not show whether it passed"

// remark is what a list adds to a run whose exit code says less than it seems.
func (r commandRun) remark() string {
	switch {
	case r.unclear:
		return "  (" + unclearExit + ")"
	case r.noTests:
		return "  (no tests ran)"
	}
	return ""
}

// checked says in words how a check ended.
func checked(exit int, noTests, toFile bool) string {
	switch {
	case exit != 0 && noTests:
		return "FAILED, no tests ran"
	case exit != 0:
		return "FAILED"
	case noTests:
		return "no tests ran"
	case toFile:
		return "no error, but its output went to a file, so nobody saw whether tests ran;"
	}
	return "passed"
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
	// The tool adds the exit code for the model; the program did not print it.
	printed := strings.TrimPrefix(r.Output, fmt.Sprintf("exit_code: %d\n", *r.ExitCode))
	run := commandRun{cmd: cmd, run: where.Ran(), folder: cfg.shownDir(action), exit: *r.ExitCode, output: lastLines(printed)}
	c := safety.ReadCheck(cmd)
	run.check, run.unclear = c.Runs && c.Shown, c.Runs && !c.Shown
	run.noTests, run.toFile = r.NoTests || c.Lists, c.ToFile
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

// key says which runs are the same command. In another folder it is another one.
func (r commandRun) key() string {
	return r.run.Place + "\x00" + r.checkKey()
}

// checkKey says which runs are the same check. A later run with network replaces
// one without it.
func (r commandRun) checkKey() string {
	return r.run.Folder + "\x00" + strings.Join(strings.Fields(r.cmd), " ")
}

// where is what a list adds to the command.
func (r commandRun) where() string {
	if r.folder == "" {
		return ""
	}
	return "  (in " + sandbox.VisibleName(r.folder) + ")"
}

// wholeLine shows a command on one line. Of a very long one the middle is left
// out, and the text says so.
func wholeLine(cmd string) string {
	const half = 1000
	r := []rune(sandbox.VisibleName(strings.TrimSpace(cmd)))
	if len(r) <= 2*half {
		return string(r)
	}
	return fmt.Sprintf("%s <%d characters not shown> %s", string(r[:half]), len(r)-2*half, string(r[len(r)-half:]))
}

// oneLine is a command in a list. It cannot look like a line of Konsolai.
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
// it did run and checks something, or else the last check of the turn. The model
// names no folder, so of the same command in several the one that failed counts.
// Without any such run it is one whose exit code is unclear.
func turnCheck(runs []commandRun, named string) (commandRun, bool) {
	if r, ok := pickRun(runs, named, func(r commandRun) bool { return r.check }); ok {
		return r, true
	}
	return pickRun(runs, named, func(r commandRun) bool { return r.unclear })
}

// plainCheckNote answers a finish call whose check proves nothing, or returns
// "" when it does. named is the command that the model gives.
func plainCheckNote(runs []commandRun, named string) string {
	if c := safety.ReadCheck(named); !c.Runs || c.Shown {
		run, ok := turnCheck(runs, named)
		if !ok || !run.unclear {
			return ""
		}
		named = run.cmd
	}
	return "not finished: the check does not count, because " + unclearExit + ": " + oneLine(named) + "\n" +
		"Run the plain command with run_shell: only the test, build or script itself, or a chain with && only. No pipe, no ; or ||, no & at the end, no if, no $(...). " +
		"Then call finish again and give exactly that command as check. If it cannot run like that, call finish again and say so in the summary."
}

func pickRun(runs []commandRun, named string, counts func(commandRun) bool) (commandRun, bool) {
	var last, match commandRun
	found, matched := false, false
	seen := map[string]bool{}
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if !counts(r) || seen[r.checkKey()] {
			continue
		}
		seen[r.checkKey()] = true
		if !found {
			last, found = r, true
		}
		if named != "" && sameCommand(r.cmd, named) && (!matched || match.exit == 0 && r.exit != 0) {
			match, matched = r, true
		}
	}
	if matched {
		return match, true
	}
	return last, found
}

// lastRuns keeps the last run of each command, failed ones first.
func lastRuns(runs []commandRun, sandboxed bool) []commandRun {
	var failed, passed []commandRun
	seen := map[string]bool{}
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if seen[r.key()] || (r.run.Place == tools.InSandbox) != sandboxed {
			continue
		}
		seen[r.key()] = true
		if r.exit != 0 {
			failed = append([]commandRun{r}, failed...)
		} else {
			passed = append([]commandRun{r}, passed...)
		}
	}
	return append(failed, passed...)
}
