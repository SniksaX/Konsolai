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
	"github.com/SniksaX/Konsolai/internal/sandbox"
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

// repeated is what the model reads when it asks for a command that already
// succeeded. The first line is also the reason in the step of the user.
func (s *runState) repeated(step int, cmd string) (reason, told string) {
	reason = fmt.Sprintf("this command already succeeded at step %d with exit 0, so it was not repeated", step)
	told = reason + ".\n"
	if ended := s.did.lastOK(cmd); ended != "" {
		told += "It ended with: " + ended + "\n"
	}
	return reason, told + "Nothing changed since then, so it would say the same again. If the task is done, call finish. If something is still wrong, this command does not show it: " +
		"look at what the program answered and at its log, change the code, or test it in another way."
}

// lastOK is the end of the output of a command that succeeded.
func (j *journal) lastOK(cmd string) string {
	what := inShort(cmd, deedWhatMax)
	for i := len(j.deeds) - 1; i >= 0; i-- {
		if d := j.deeds[i]; d.tool == "run_shell" && d.ok && d.what == what {
			_, last, _ := strings.Cut(d.result, ": ")
			return last
		}
	}
	return ""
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
