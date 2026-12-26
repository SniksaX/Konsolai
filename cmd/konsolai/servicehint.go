package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// serviceHintConfirmer decorates the one-shot/REPL terminal confirmer with the
// B6 local-service question. A non-interactive run (or a redirected stdin) keeps
// the plain failure path instead of inventing an answer.
type serviceHintConfirmer struct {
	agent.Confirmer
	tty bool
	in  io.Reader
	out io.Writer
	// clarify is true in the REPL, where someone can answer the clarifying
	// question; a one-shot run answers it as non-interactive (skipped).
	clarify bool
}

// hasTerminal is replaced by tests, which may run in a terminal.
var hasTerminal = ui.HasTerminal

// withServiceHint wraps one confirmer with the local-service hint. clarify
// enables the clarifying question (the REPL only).
func withServiceHint(inner agent.Confirmer, clarify bool) agent.Confirmer {
	return &serviceHintConfirmer{Confirmer: inner, tty: stdinIsTTY(), in: os.Stdin, out: os.Stderr, clarify: clarify}
}

// AskClarification asks the model's clarifying question in the REPL. A one-shot
// run, piped stdin or any run with --yes has nobody to ask: the question is
// skipped, never answered with an option.
func (c *serviceHintConfirmer) AskClarification(question string, options []string) (agent.ClarifyAnswer, error) {
	if c == nil || !c.clarify || !c.tty {
		return agent.ClarifyAnswer{NonInteractive: true}, nil
	}
	ask, ok := c.Confirmer.(interaction.Interactor)
	if !ok {
		return agent.ClarifyAnswer{NonInteractive: true}, nil
	}
	return agent.AskClarificationVia(context.Background(), ask, question, options)
}

// ConfirmServiceHint asks the ONE question for a check command that cannot reach
// a local service. Enter, EOF and anything else continue without retrying; only
// an explicit r/retry re-runs the check, and s/stop stops the turn.
func (c *serviceHintConfirmer) ConfirmServiceHint(cmd, hostPort string) (agent.ServiceHintDecision, error) {
	if c == nil || !c.tty || c.in == nil || c.out == nil {
		return agent.ServiceHintContinue, nil
	}
	fmt.Fprintf(c.out, "%s needs a service on %s that isn't reachable.\nStart it and retry / Continue without this check / Stop [r/c/s]: ", cmd, hostPort)
	line, err := bufio.NewReader(c.in).ReadString('\n')
	if err != nil && line == "" {
		return agent.ServiceHintContinue, nil
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "r", "retry":
		return agent.ServiceHintRetry, nil
	case "s", "stop":
		return agent.ServiceHintStop, nil
	default:
		return agent.ServiceHintContinue, nil
	}
}

// The embedded interface hides what the confirmer can do besides Confirm and
// ConfirmForced, so the other questions are passed on here.

func (c *serviceHintConfirmer) ConfirmSensitive(summary, preview string) (interaction.Decision, string, error) {
	if ask, ok := c.Confirmer.(interface {
		ConfirmSensitive(summary, preview string) (interaction.Decision, string, error)
	}); ok {
		return ask.ConfirmSensitive(summary, preview)
	}
	return c.Confirmer.ConfirmForced(summary, preview)
}

func (c *serviceHintConfirmer) ConfirmRunWritten(summary, preview string) (interaction.Decision, string, error) {
	if ask, ok := c.Confirmer.(interface {
		ConfirmRunWritten(summary, preview string) (interaction.Decision, string, error)
	}); ok {
		return ask.ConfirmRunWritten(summary, preview)
	}
	return interaction.Reject, "", nil
}

func (c *serviceHintConfirmer) AskQuestion(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	if !c.tty && !hasTerminal() {
		return interaction.Answer{}, agent.ErrNobodyToAsk
	}
	if ask, ok := c.Confirmer.(agent.QuestionAsker); ok {
		return ask.AskQuestion(ctx, q)
	}
	return interaction.Answer{}, agent.ErrNobodyToAsk
}

func (c *serviceHintConfirmer) WatchCheck(ctx context.Context, command string) bool {
	if w, ok := c.Confirmer.(agent.CheckWatcher); ok {
		return w.WatchCheck(ctx, command)
	}
	return false
}

// CanAnswer implements agent.CanAsk: a one-shot run without a terminal has
// nobody to answer.
func (c *serviceHintConfirmer) CanAnswer() bool { return c.tty || hasTerminal() }

// OnAsked implements interaction.Watched.
func (c *serviceHintConfirmer) OnAsked(fn func(interaction.Asked)) {
	if w, ok := c.Confirmer.(interaction.Watched); ok {
		w.OnAsked(fn)
	}
}

// ConfirmPlan passes on the question about a plan.
func (c *serviceHintConfirmer) ConfirmPlan(summary, preview string) (interaction.Decision, string, error) {
	if ask, ok := c.Confirmer.(interface {
		ConfirmPlan(summary, preview string) (interaction.Decision, string, error)
	}); ok {
		return ask.ConfirmPlan(summary, preview)
	}
	return c.Confirmer.Confirm(summary, preview)
}
