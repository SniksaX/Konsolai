package agent

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// A try-first turn has no plan to approve. The model works in the sandbox at
// once, and the user decides at the end, with the diffs and a fresh check.

var (
	// ErrWorkTime ends a round of a try-first turn after its working time.
	ErrWorkTime = errors.New("agent: the time limit was reached")
	// ErrSameFailure ends a round whose command keeps failing the same way.
	ErrSameFailure = errors.New("agent: the same command failed the same way")
	// ErrSandboxLost ends a try-first turn whose sandbox is gone.
	ErrSandboxLost = errors.New("agent: the sandbox was lost")
)

const (
	sameFailNote = 3
	sameFailStop = 5
)

const (
	// TryFirstExploreNote replaces the note that asks for a plan.
	TryFirstExploreNote = "note: you have read enough to start. Make the first change now, or call finish if nothing has to change."
	startNote           = "Nothing has changed yet, and nobody has to approve a plan. Do the work now with the tools. If nothing has to change, call finish and say why."
	unfinishedNote      = "An answer without a tool ends your turn, and others still work for you. Go on with the tools: wait for them, take over their work, and call finish at the end. Only when you cannot go on without the user, write again what you need."
	goOnNote            = "The user lets you go on with the same task: the limits start again. Your changes still wait in the sandbox. Do not repeat what failed, or a command that already ran while nothing changed; try another way, or call finish and say what is missing."
	mcpWaitsReason      = "in this turn the project's files wait in the sandbox, and an MCP server cannot see them; use write_file or edit_file"
	mcpWhereReason      = "the folder of this MCP server is not known, so the file could be in the project, whose files wait in the sandbox in this turn; use write_file or edit_file, or give a full path outside the project"
)

const tryFirstRules = `You work in a sandbox copy of the project. Nothing you change reaches the project until the user has seen all of it, with the diffs, at the end of the turn.
The rules in the user's messages come before the rules here. When a message wants a yes, an OK or a confirmation before you write code or change files, and the user has not said it yet, change nothing: answer with what the message asks for, say what you wait for, and call finish.
Otherwise do not ask for permission and do not wait: start at once, run the project's own tests, build or linter, read what fails, fix it, and run them again.
In a larger task, say in one or two sentences what you will do, in the same message as your first tool call.
MCP servers and background agents see the project without your changes.
A command with network sees them only when you name them. To add a dependency, call run_shell with needs "network" and list in files the changed files that the command reads or writes, such as package.json and package-lock.json. The user is asked every time. A check with network counts only when it got all your changes.
Do not change a test only to make it pass. If a test is wrong, say so in the summary.
Do not commit: the user can ask for that after keeping the changes.
In finish, set check to the one command that shows best that the result works, exactly as you ran it with run_shell and without network. Run it as one plain command or a chain with && only: after a semicolon or ||, or inside if, the exit code does not show whether it passed, and it does not count. "2>&1 | tail -20" at the end is fine, for a check and for an install: the exit code is still that of the command in front, so do not run it again only to have it without tail. Only tail with a line count is read like that; after any other pipe it does not count. It runs again before the user decides. A test, a build, a type check or a linter counts as a check, and so does a script of the project that you name there. Code in the command line, such as node -e or python -c, never counts: write a small test file instead. Say in the summary only what you saw; the user sees the result of that run.
Put cookies, logs, saved responses and other files that only your tests need into the scratch folder: run that command, such as curl, with cwd "scratch". They do not belong in the project, and neither does a database that a try of the app makes: when it runs from the project, let it write to a folder of mktemp -d. A script of your own tries that needs the code of the project goes into a folder scratch of the project, and you run it from the project, as in node scratch/try.mjs, not with cwd "scratch": that is another folder. Nothing in it is kept, so a real test goes to the tests of the project.
Build output such as dist, build, .next, target or coverage is not kept unless the user asks for it, because a build makes it again. Never put source files there.`

// TryFirstPrompt turns the prompt of a plan-first turn into the one of a
// try-first turn: every line about plans and export goes.
func TryFirstPrompt(base string) string {
	var out []string
	for _, line := range strings.Split(base, "\n") {
		switch {
		case strings.HasPrefix(line, "  2. Call propose_plan"):
			line = "  2. Start. There is no plan to approve."
		case strings.Contains(line, "propose_plan"), strings.Contains(line, "export_doc"):
			continue
		}
		out = append(out, strings.Replace(line, "Plan only what the user asked for.", "Do only what the user asked for.", 1))
	}
	return strings.Join(out, "\n") + "\n" + tryFirstRules
}

// numbers hides what differs between two runs of a command that fails for the
// same reason: dates, times, addresses, counters.
var numbers = regexp.MustCompile(`[0-9]+(?:[-/][0-9]+){2}|[0-9]+(?::[0-9]+)+(?:[.,][0-9]+)?(?:[+-][0-9]{2}:?[0-9]{2})?|0x[0-9a-fA-F]+|[0-9]+(?:\.[0-9]+)*`)

// counted are words whose number says how far the work is: "7 errors" and then
// "3 errors" is progress. ERROR and WARNING are levels of a log, with a process
// or a time next to them.
var counted = map[string]bool{
	"error": true, "errors": true, "fail": true, "failed": true, "failure": true, "failures": true, "failing": true,
	"problem": true, "problems": true, "issue": true, "issues": true, "warning": true, "warnings": true,
	"pass": true, "passed": true, "passing": true,
}

func isCounted(word string) bool {
	return word != "ERROR" && word != "WARNING" && counted[strings.ToLower(word)]
}

// sameResult is an output without the numbers that say nothing.
func sameResult(output string) string {
	var b strings.Builder
	last := 0
	for _, at := range numbers.FindAllStringIndex(output, -1) {
		from, to := at[0], at[1]
		b.WriteString(output[last:from])
		if n := output[from:to]; !strings.ContainsAny(n, ".x:/-") && counts(output, from, to) {
			b.WriteString(n)
		} else {
			b.WriteString("#")
		}
		last = to
	}
	b.WriteString(output[last:])
	return b.String()
}

// counts reports a number with one of the counted words next to it, as in
// "3 failed", "errors: 3" or "fail 3".
func counts(s string, from, to int) bool {
	after := strings.TrimLeft(s[to:min(len(s), to+20)], " \t")
	word := after[:len(after)-len(strings.TrimLeftFunc(after, unicode.IsLetter))]
	if after != s[to:min(len(s), to+20)] && isCounted(word) {
		return true
	}
	if to < len(s) && unicode.IsLetter(rune(s[to])) {
		return false // a time, such as 3s
	}
	before := strings.TrimRight(s[max(0, from-20):from], " \t:=")
	word = before[len(strings.TrimRightFunc(before, unicode.IsLetter)):]
	return isCounted(word)
}

// sameFailure counts how often a command failed with the same result.
func (s *runState) sameFailure(folder, cmd, output string) int {
	if s.fails == nil {
		s.fails = map[string]int{}
	}
	key := folder + "\x00" + foldSpace(cmd) + "\x00" + sameResult(output)
	s.fails[key]++
	return s.fails[key]
}

// waits reports an action that changes the sandbox only. It needs no question:
// the user sees its result at the end.
func (cfg Config) waits(action tools.Action) bool {
	w, ok := action.(interface{ Waits() bool })
	return cfg.TryFirst && ok && w.Waits()
}

// lost ends a try-first turn whose sandbox is gone.
func (cfg Config) lost() error {
	if !cfg.TryFirst {
		return nil
	}
	if why := cfg.Box.Lost(); why != "" {
		return fmt.Errorf("%w: %s", ErrSandboxLost, why)
	}
	return nil
}

// asked counts the questions of a turn and the time the user took.
type asked struct {
	n    int
	took time.Duration
}

func (a *asked) since(start time.Time) {
	if a != nil {
		a.n++
		a.took += time.Since(start)
	}
}

func (a *asked) time() time.Duration {
	if a == nil {
		return 0
	}
	return a.took
}

// carry is what a turn keeps between its rounds. A plan-first turn has one.
type carry struct {
	msgs    []llm.Message
	userIdx int
	task    string
	state   *runState
	st      Stats
	tools   *tools.Registry
	// yes and no remember the answers about single files, by path, with the
	// version the user saw.
	yes, no map[string]string
	// byUser says that the user stopped the round.
	byUser bool
	// whole says that everything that waited is in the project.
	whole bool
	// unbuilt names the build output that was not kept, or is "".
	unbuilt string
	// stuck is the kind of the last stop in which the model brought nothing new,
	// wentOn that the user let it go on after that, and again that it then
	// stopped the same way.
	stuck         error
	wentOn, again bool
	// held says that the work can come back, see Config.Hold.
	held bool
	// look is the last look at the page, or nil. looks counts them since the user
	// last wanted something changed.
	look  *looked
	looks int
	// askedStart says that the model was asked how to start the app of the page.
	askedStart bool
	// part is what is ready while the turn goes on, or "". keptPart says that the user kept
	// one already. See Config.ShowNow.
	part     string
	keptPart bool
}

// Held is a try-first turn whose work the user did not keep. With its Box it is
// all that is needed to ask again, or to go on.
type Held struct {
	c *carry
	// stop is why the last round ended early, or nil.
	stop error
}

// nextRound clears what counts against one round only.
func (s *runState) nextRound() {
	s.stall, s.explore, s.consecFail, s.prepRejects, s.userRejects = 0, 0, 0, 0, 0
	s.prepRejectKey, s.userRejectKey = "", ""
	s.noteSent, s.toolsGone, s.goneNoteAdded, s.refused, s.shellFail, s.markupNudged = false, false, false, false, false, false
	s.checkNoted, s.appRefused, s.openNudged = false, false, false
	s.readonlyAfterNote = 0
	if s.afterLook == "" {
		// Nobody asked the user before a round after a look, so its time goes on.
		s.check, s.start, s.look, s.work = "", nil, nil, 0
	}
	s.fails, s.failedWith, s.stuckOn, s.closed = nil, nil, "", false
	clear(s.seenFail)
}

// Run works on one request. In a try-first turn it also asks the user at the
// end, and goes on when the user wants something changed.
func Run(ctx context.Context, cfg Config, systemContext, task string) error {
	c := &carry{task: task}
	cfg.asked = &asked{}
	defer func() { cfg.endStats(c) }()
	var err error
	if cfg.Held != nil {
		c, err = cfg.Held.c, cfg.Held.stop
		// The tools of the turn before belong to its frontend.
		c.held = false
		c.state.planClosed = true // its changes wait
		c.tools, c.st = nil, Stats{Pricing: cfg.Pricing, Serving: cfg.Serving, RouterTime: cfg.RouterTime, LastPromptTokens: c.st.LastPromptTokens}
		if !cfg.Reopen {
			cfg.resume(ctx, c, task)
		}
	}
	if !cfg.Reopen {
		err = cfg.steps(ctx, systemContext, c)
	}
	if errors.Is(err, errPlanStopped) {
		return err // nothing waits, so there is nothing to ask about
	}
	for cfg.TryFirst && !cfg.Part && c.state != nil {
		if errors.Is(err, errShowNow) {
			err = nil
		}
		live, again, reviewed := cfg.review(ctx, c, err)
		if !again {
			return cfg.startKept(live, c, reviewed)
		}
		// A stop ended the old context, and the turn goes on in a new one.
		ctx = live
		err = cfg.steps(ctx, systemContext, c)
	}
	return err
}

// limitReason says in plain words why a round stopped early, and whether going
// on can help. An empty reason is a normal end.
func (cfg Config) limitReason(err error) (reason string, goOn bool) {
	switch {
	case err == nil, errors.Is(err, ErrRefused):
		return "", false
	case errors.Is(err, ErrSandboxLost):
		return strings.TrimPrefix(err.Error(), "agent: "), false
	case errors.Is(err, ErrContextOverflow):
		return "the conversation no longer fits the model", false
	case llm.IsDropped(err):
		return "the connection to the provider dropped and did not come back", true
	case errors.Is(err, llm.ErrIdleTimeout):
		return "the model server stopped responding", true
	case llm.IsUnavailable(err):
		return "the model server is not available right now", true
	case llm.ConnectionFailed(err):
		return "the model server is unreachable", true
	case errors.As(err, new(*llm.DayLimitError)):
		return err.Error(), false
	case errors.Is(err, llm.ErrReasoningTruncated):
		return "the model spent all its output on reasoning, also with more room and without thinking", true
	case errors.Is(err, ErrMaxSteps):
		return fmt.Sprintf("the step limit was reached (%d steps)", cfg.MaxSteps), true
	case errors.Is(err, ErrWorkTime):
		return fmt.Sprintf("the time limit was reached (%s of work)", minutes(cfg.WorkLimit)), true
	case errors.Is(err, ErrStalled):
		return "three steps in a row brought nothing new", true
	}
	return strings.TrimPrefix(err.Error(), "agent: "), true
}

func minutes(d time.Duration) string {
	if d < 2*time.Minute && d != time.Minute {
		return d.String()
	}
	if d == time.Minute {
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", int(d/time.Minute))
}
