package agent

import (
	"context"
	"fmt"
	"slices"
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
	// mark is the state of the waiting files after the command. changed says that
	// a command with network changed them itself.
	mark    string
	changed bool
	// overtaken says that a later command outside the sandbox can have changed
	// the project. The mark does not show that.
	overtaken bool
	// dropped says that the result was thrown away. The exit code can then be
	// unknown.
	dropped, noExit bool
	// check says that the exit code shows whether something passed, and unclear
	// that something ran that the exit code says nothing about.
	check, unclear bool
	// known says that it is a test, a build, a type check or a linter, and inline
	// that its code stands in the command line. See counts.
	known, inline bool
	// noTests says that it executed no test, toFile that its output went to a
	// file, and cut that "| tail" can have cut off whether a test ran.
	noTests, toFile, cut bool
}

// unclearExit is what is said about a check whose failure can stay hidden.
const unclearExit = "the exit code does not show whether it passed"

// remark is what a list adds to a run whose exit code says less than it seems,
// and to one with network that got some of the waiting files.
func (r commandRun) remark() string {
	text := r.saw()
	if r.overtaken {
		text += "  (a later command outside the sandbox can have changed the project)"
	}
	if r.dropped {
		text += "  (its result was not taken)"
	}
	return text + r.doubt()
}

func (r commandRun) saw() string {
	switch {
	case len(r.run.Saw) == 0:
		return ""
	case r.run.Unseen == 0:
		return "  (it saw all changes of that moment)"
	}
	return "  (of the changes it saw only " + shortList(r.run.Saw) + ")"
}

func (r commandRun) doubt() string {
	switch {
	case r.unclear:
		return "  (" + unclearExit + ")"
	case r.noTests:
		return "  (no tests ran)"
	case r.cut && r.exit == 0:
		return "  (" + cutOutput + ")"
	}
	return ""
}

// cutOutput is what is said about a run whose "| tail" shows no test.
const cutOutput = "only the end of its output was seen, so nobody saw whether tests ran"

// howEnded says in words how a check ended.
func howEnded(exit int, noTests, toFile, cut bool) string {
	switch {
	case exit != 0 && noTests:
		return "FAILED, no tests ran"
	case exit != 0:
		return "FAILED"
	case noTests:
		return "no tests ran"
	case toFile:
		return "no error, but its output went to a file, so nobody saw whether tests ran;"
	case cut:
		return "no error, but " + cutOutput + ";"
	}
	return "passed"
}

// markBefore remembers the waiting files before a command with network, which
// never runs again. They tell whether it changed them itself.
func (cfg Config) markBefore(ctx context.Context, state *runState, action tools.Action) {
	where, ok := action.(interface{ Ran() tools.ShellRun })
	if cfg.TryFirst && ok && where.Ran().Place == tools.WithNetwork {
		state.before = cfg.waitingMark(ctx)
	}
}

// maxRuns bounds the list. The first ones say the least about the result.
const maxRuns = 200

// noteRun remembers a command and returns the changed files it leaves.
func (cfg Config) noteRun(ctx context.Context, state *runState, action tools.Action, r tools.Result) {
	where, ok := action.(interface{ Ran() tools.ShellRun })
	if !cfg.TryFirst || !ok || r.ExitCode == nil && !r.Dropped {
		return
	}
	cmd, _ := commandOf(action)
	exit := -1
	if r.ExitCode != nil {
		exit = *r.ExitCode
	}
	// The tool adds the exit code for the model; the program did not print it.
	printed := strings.TrimPrefix(r.Output, fmt.Sprintf("exit_code: %d\n", exit))
	run := commandRun{cmd: cmd, run: where.Ran(), folder: cfg.shownDir(action), exit: exit, output: lastLines(printed), dropped: r.Dropped, noExit: r.ExitCode == nil}
	c := safety.ReadCheck(cmd)
	run.check, run.unclear = c.Runs && c.Shown, c.Runs && !c.Shown
	run.known, run.inline = c.Known, c.Inline
	run.noTests, run.toFile, run.cut = r.NoTests || c.Lists, c.ToFile, r.Cut
	if action.Kind() != tools.ReadOnly {
		state.acted = true
	}
	left, err := cfg.Box.Changes(ctx)
	if err == nil {
		run.mark = left.Mark
	}
	state.noteBuild(run, left, err == nil)
	switch {
	case run.run.Place == tools.WithNetwork:
		run.changed = state.before != run.mark
	case run.run.Place == tools.OnHost && action.Kind() != tools.ReadOnly:
		for i := range state.runs {
			if state.runs[i].run.Place != tools.InSandbox {
				state.runs[i].overtaken = true
			}
		}
	}
	if r.IsError && exit > 0 && !r.Dropped {
		state.noteFailed(run)
	}
	state.runs = append(state.runs, run)
	if len(state.runs) > maxRuns {
		state.runs = state.runs[len(state.runs)-maxRuns:]
	}
}

// proofKey stands for the same command in the same folder.
func proofKey(r commandRun) string { return r.run.Folder + "\x00" + strings.TrimSpace(r.cmd) }

// noteFailed remembers for the whole turn that a command failed. A timeout or a
// result that was thrown away is no failure of what it tests.
func (s *runState) noteFailed(r commandRun) {
	if s.failedRuns == nil {
		s.failedRuns = map[string]bool{}
	}
	s.failedRuns[proofKey(r)] = true
}

// missedChanges reports a command of a try-first turn that ran without some of
// the waiting changes.
func (cfg Config) missedChanges(action tools.Action) bool {
	a, ok := action.(interface{ Ran() tools.ShellRun })
	return ok && cfg.TryFirst && a.Ran().Unseen > 0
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

// lastLines keeps the end of an output, short enough for a question and without
// its colors.
func lastLines(output string) string {
	output = sandbox.NoColors(output)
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
	return r.run.Folder + "\x00" + foldSpace(r.cmd)
}

// foldSpace makes commands equal that differ only in white space that means
// nothing. In quotes it counts. Where quotes can stand in quotes, or a text
// follows the command, nothing is folded.
func foldSpace(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	for _, hard := range []string{"$(", "`", "${", "<<", "$'"} {
		if strings.Contains(cmd, hard) {
			return cmd
		}
	}
	var b strings.Builder
	quote, space := byte(0), false
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		if quote == 0 && (c == ' ' || c == '\t') {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteByte(c)
		switch {
		case c == '\\' && quote != '\'' && i+1 < len(cmd):
			i++
			b.WriteByte(cmd[i])
		case c == quote:
			quote = 0
		case quote == 0 && (c == '\'' || c == '"'):
			quote = c
		}
	}
	return b.String()
}

// where is what a list adds to the command.
func (r commandRun) where() string {
	if r.folder == "" {
		return ""
	}
	return "  (in " + r.folder + ")"
}

// wholeCommand shows a command with its line breaks. Of a very long one the
// middle is left out, and the text says so.
func wholeCommand(cmd string) string {
	const half = 1000
	r := []rune(sandbox.ShownCommand(cmd))
	if len(r) <= 2*half {
		return string(r)
	}
	return fmt.Sprintf("%s <%d characters not shown> %s", string(r[:half]), len(r)-2*half, string(r[len(r)-half:]))
}

// shortCommand is a command in a list, with its line breaks.
func shortCommand(cmd string) string { return cutText(sandbox.ShownCommand(cmd)) }

// oneLine is a command in a sentence. It cannot look like a line of Konsolai.
func oneLine(cmd string) string { return cutText(sandbox.FirstLine(cmd)) }

func cutText(s string) string {
	if r := []rune(s); len(r) > evidenceWidth {
		return string(r[:evidenceWidth]) + " ..."
	}
	return s
}

// namedCheck is the check that finish named, as run_shell would run it. folder
// is empty when the model named none.
type namedCheck struct{ text, cmd, folder string }

func (cfg Config) namedCheck(text string) namedCheck {
	cmd, folder := tools.CheckPlace(cfg.Guard, text)
	return namedCheck{text, cmd, folder}
}

func (n namedCheck) is(r commandRun) bool {
	return n.cmd != "" && foldSpace(n.cmd) == foldSpace(r.cmd) && (n.folder == "" || n.folder == r.run.Folder)
}

// counts reports a run that says something about the project: a test, a build, a
// type check or a linter, or what the model named as its check. Code that stands
// in the command line, as in node -e, never does: it is no part of the project,
// and nobody has read it.
func (n namedCheck) counts(r commandRun) bool { return r.known || !r.inline && n.is(r) }

// missing reports a named check that is not among the runs. A full list has
// lost its first ones, so it cannot tell.
func (n namedCheck) missing(runs []commandRun) bool {
	return n.cmd != "" && len(runs) < maxRuns && !slices.ContainsFunc(runs, n.is)
}

// onOldCode reports a run with network or outside the sandbox that did not see
// what waits now, with this mark, or the project as it is now. It says nothing
// about these changes. Neither does one whose result was thrown away.
func (r commandRun) onOldCode(mark string) bool {
	return r.run.Place != tools.InSandbox && (r.run.Unseen > 0 || r.overtaken || r.dropped || mark == "" || r.mark != mark)
}

// turnCheck picks the command that is run again: the one the model named, when
// it did run and checks something, or else the last check of the turn. Of the same
// command in several folders the one that failed counts, unless the model named
// the folder.
// Without any such run it is one whose exit code is unclear. A run on the old
// code never counts. mark is the state of the waiting files.
func turnCheck(runs []commandRun, named namedCheck, mark string) (commandRun, bool) {
	if r, ok := pickRun(runs, named, func(r commandRun) bool { return r.check && named.counts(r) && !r.onOldCode(mark) }); ok {
		return r, true
	}
	return pickRun(runs, named, func(r commandRun) bool { return r.unclear && named.counts(r) && !r.onOldCode(mark) })
}

// plainCheckNote answers a finish call whose check proves nothing, or returns
// "" when it does. named is the command that the model gives.
func plainCheckNote(runs []commandRun, named namedCheck, mark string) string {
	text := named.text
	c := safety.ReadCheck(named.cmd)
	if c.Runs && c.Inline && !c.Known {
		return "not finished: the check does not count, because its code stands in the command line and is no part of the project: " + oneLine(text) + "\n" +
			"Run the project's own test, build, type check or linter with run_shell, or write a small test file and run that. " +
			"Then call finish again and give exactly that command as check. If there is none, call finish again without a check and say in the summary what was not tested."
	}
	if !c.Runs || c.Shown {
		run, ok := turnCheck(runs, named, mark)
		if !ok || !run.unclear {
			return ""
		}
		text = run.cmd
	}
	return "not finished: the check does not count, because " + unclearExit + ": " + oneLine(text) + "\n" +
		"Run the plain command with run_shell: only the test, build or script itself, or a chain with && only. Each command may end with \"2>&1 | tail -20\"; no other pipe, no ; or ||, no & at the end, no if, no $(...). " +
		"Then call finish again and give exactly that command as check. If it cannot run like that, call finish again and say so in the summary."
}

func pickRun(runs []commandRun, named namedCheck, counts func(commandRun) bool) (commandRun, bool) {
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
		if named.is(r) && (!matched || match.exit == 0 && r.exit != 0) {
			match, matched = r, true
		}
	}
	if matched {
		return match, true
	}
	return last, found
}

// lastRuns keeps the last run of each command, failed ones first.
func lastRuns(runs []commandRun, wanted func(commandRun) bool) []commandRun {
	var failed, passed []commandRun
	seen := map[string]bool{}
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if seen[r.key()] || !wanted(r) {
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
