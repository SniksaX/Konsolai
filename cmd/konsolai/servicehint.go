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
