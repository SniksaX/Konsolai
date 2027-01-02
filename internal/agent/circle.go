package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// ErrStoppedKept ends a turn that stopped early and whose changes the user kept.
var ErrStoppedKept = errors.New("agent: stopped early, and the changes were kept")

// keptStop is ErrStoppedKept with the reason for the user. cause is set only
// when the connection to the model failed, so that the turn can go on.
type keptStop struct {
	reason string
	cause  error
}

func (k *keptStop) Error() string { return ErrStoppedKept.Error() + ": " + k.reason }

func (k *keptStop) Unwrap() []error {
	if k.cause == nil {
		return []error{ErrStoppedKept}
	}
	return []error{ErrStoppedKept, k.cause}
}

func stoppedKept(reason string, stop error) error {
	if !llm.ConnectionFailed(stop) {
		stop = nil
	}
	return &keptStop{reason: reason, cause: stop}
}

// circleCmdMax bounds a command in the reason of a stop.
const circleCmdMax = 90

// okRun is a command that ended with exit 0: its step and the end of its output.
// For a look at a page, looks counts how often it was opened in the same way.
type okRun struct {
	step  int
	tail  string
	looks int
}

// pageTool opens a page in a browser. Its steps and measures are all in the call,
// so the same call shows the same as long as nothing changed.
const pageTool = "see_page"

// sameLooks is how often the same look is taken: once more can show what moves.
const sameLooks = 2

func lookKey(call llm.ToolCall) string {
	return pageTool + "\x00" + canonicalJSON(call.Function.Arguments)
}

// noteLook remembers a look that worked. It goes away with the commands that
// ran: as soon as a file changed or another command ran.
func (s *runState) noteLook(call llm.ToolCall, step int) {
	key := lookKey(call)
	s.shellOK[key] = okRun{step: step, looks: s.shellOK[key].looks + 1}
}

// askedBefore says whether a call asks again for what it got while nothing
// changed: the reason for the user and what the model reads, or "".
func (s *runState) askedBefore(call llm.ToolCall, action tools.Action, g *safety.Guard) (reason, told string) {
	switch call.Function.Name {
	case "run_shell":
		if ran, ok := s.shellOK[shellOKKey(action, g)]; ok {
			return ran.repeated()
		}
	case pageTool:
		if ran := s.shellOK[lookKey(call)]; ran.looks >= sameLooks {
			reason = fmt.Sprintf("it already looked at this page %d times in this way, the last time at step %d, and nothing changed since", ran.looks, ran.step)
			// The words of the page are not said again: they stand above, marked as text of the page.
			return reason, fmt.Sprintf("you already looked at this page %d times in exactly this way, the last time at step %d, and nothing changed since. The answer stands above and stays the same. Go on to the next point, change something, or finish.", ran.looks, ran.step)
		}
	}
	return "", ""
}

// repeated is what the model reads when it asks again for a command that ran
// with exit 0 while nothing changed. Exit 0 says nothing about whether the work
// is right, so it gets the output again and no advice to finish. The first line
// is also the reason in the step of the user.
func (r okRun) repeated() (reason, told string) {
	reason = fmt.Sprintf("this command already ran at step %d with exit 0, and it is not run again while nothing changed", r.step)
	if r.tail == "" {
		return reason, reason + ".\nIt had no output then."
	}
	return reason, reason + ".\nThe last lines of its output then:\n" + r.tail
}

// ranTail is the end of what a command said, without the line of its exit code.
func ranTail(output string) string {
	if first, rest, _ := strings.Cut(output, "\n"); strings.HasPrefix(first, "exit_code: ") {
		output = rest
	}
	return lastLines(output)
}

// circle ends a round that asks for the same thing again and again. why is for
// the user, and told is what the model reads when it may go on.
func (s *runState) circle(why, told string) error {
	s.stuckOn = told
	return fmt.Errorf("%w: %s", ErrRejected, why)
}

// shownCmd is a command in a sentence for the user.
func shownCmd(cmd string) string {
	return "`" + sandbox.VisibleName(redact.String(inShort(cmd, circleCmdMax))) + "`"
}

// stuckKind is the kind of a stop in which the model brings nothing new, or nil.
// The limits of steps and time are none: work can go on after them.
func stuckKind(stop error) error {
	for _, kind := range []error{ErrRejected, ErrSameFailure, ErrStalled} {
		if errors.Is(stop, kind) {
			return kind
		}
	}
	return nil
}

// stoppedBy remembers how a round ended. again says that the user let it go on
// after a stop of the same kind.
func (c *carry) stoppedBy(stop error) {
	kind := stuckKind(stop)
	c.again = kind != nil && kind == c.stuck && c.wentOn
	c.stuck, c.wentOn = kind, false
}

// stuckNote is what the model must know before it goes on after a circle.
func (c *carry) stuckNote() string {
	if c.stuck == nil {
		return ""
	}
	note := " You went round in circles."
	if c.state.stuckOn != "" {
		note += " " + c.state.stuckOn
	}
	return note + " The same again stops the turn. Do something else now: first say in one sentence what is really wrong, then take another way."
}

// closingNote asks for the answer of a turn that stopped early.
const closingNote = "The turn was stopped early: %s. The user kept the changes, and they are in the project now. You have no tools any more. " +
	"Answer the user now, in the language of the request and in a few short sentences: what works, what does not work yet, and what was not tested. " +
	"Say only what you saw in this turn, and do not call anything tested that you did not see pass."

// closing makes one last call without tools, so that a turn that stopped early
// ends with an answer. Without one the reason of the stop has to do.
func (cfg Config) closing(ctx context.Context, rec Recorder, c *carry, stop error, reason string) {
	if c.state.closed || ctx.Err() != nil || llm.ConnectionFailed(stop) || errors.As(stop, new(*llm.DayLimitError)) {
		return
	}
	note := fmt.Sprintf(closingNote, reason)
	c.msgs = append(c.msgs, llm.Message{Role: llm.RoleUser, Content: note})
	_ = rec.Message(ctx, llm.Message{Role: llm.RoleSystem, Content: note})
	_, maxTok, _, err := PrepareCall(cfg.Client, c.msgs, nil, cfg.Intent)
	if errors.Is(err, ErrContextOverflow) {
		c.msgs, c.userIdx = cfg.compact(c.msgs, c.userIdx, c.task, c.state)
		_, maxTok, _, err = PrepareCall(cfg.Client, c.msgs, nil, cfg.Intent)
	}
	if err != nil {
		return
	}
	temp := cfg.Temperature
	if temp == 0 {
		temp = 0.2
	}
	busy := startBusy(cfg, "agent-summary", "summing up")
	start := time.Now()
	msg, usage, err := cfg.completeWithModelStatus(ctx, c.msgs, nil, llm.ChatOptions{
		Temperature: temp, MaxTokens: maxTok, Trace: cfg.CallTrace,
		OnProgress: func(p llm.Progress) { busy.SetLabel(ProgressLabel("summing up", p)) },
	})
	busy.Stop()
	if err != nil {
		if cfg.Trace && cfg.Err != nil {
			fmt.Fprintln(cfg.Err, "closing answer:", err)
		}
		return
	}
	c.st.Steps++
	c.st.noteModel(time.Since(start))
	c.st.PromptTokens += usage.PromptTokens
	c.st.CachedTokens += usage.CachedTokens
	c.st.CompletionTokens += usage.CompletionTokens
	c.st.ReasoningTokens += usage.ReasoningTokens
	if usage.PromptTokens > 0 {
		c.st.LastPromptTokens = usage.PromptTokens
	}
	text := trimLeadingBlanks(msg.Content)
	if strings.TrimSpace(text) == "" || leaksToolMarkup(text) {
		return
	}
	emit(cfg, event.AnswerEnded{Text: text, Kind: event.AnswerFinal})
	final := llm.Message{Role: llm.RoleAssistant, Content: text}
	c.msgs = append(c.msgs, final)
	_ = rec.Message(ctx, final)
}
