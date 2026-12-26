package repl

import (
	"context"
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/interaction"
)

// replServiceHint decorates the REPL confirmer with the B6 local-service
// question, reading the answer through the REPL editor so its history, arrows
// and paste keep working.
type replServiceHint struct {
	agent.Confirmer
	read func(context.Context, string) (string, error)
}

// newServiceHintConfirmer wraps one confirmer with the local-service hint.
func newServiceHintConfirmer(inner agent.Confirmer, read func(context.Context, string) (string, error)) agent.Confirmer {
	return &replServiceHint{Confirmer: inner, read: read}
}

// AskClarification asks the model's clarifying question through the REPL's
// terminal interactor; the REPL always has someone to answer.
func (h *replServiceHint) AskClarification(question string, options []string) (agent.ClarifyAnswer, error) {
	if h == nil {
		return agent.ClarifyAnswer{NonInteractive: true}, nil
	}
	ask, ok := h.Confirmer.(interaction.Interactor)
	if !ok {
		return agent.ClarifyAnswer{NonInteractive: true}, nil
	}
	return agent.AskClarificationVia(context.Background(), ask, question, options)
}

// ConfirmServiceHint asks the ONE question for a check command that cannot reach
// a local service; a cancelled prompt continues without retrying.
func (h *replServiceHint) ConfirmServiceHint(cmd, hostPort string) (agent.ServiceHintDecision, error) {
	if h == nil || h.read == nil {
		return agent.ServiceHintContinue, nil
	}
	prompt := fmt.Sprintf("%s needs a service on %s that isn't reachable.\nStart it and retry / Continue without this check / Stop [r/c/s]: ", cmd, hostPort)
	line, err := h.read(context.Background(), prompt)
	if err != nil {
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

func (h *replServiceHint) ConfirmSensitive(summary, preview string) (interaction.Decision, string, error) {
	if ask, ok := h.Confirmer.(interface {
		ConfirmSensitive(summary, preview string) (interaction.Decision, string, error)
	}); ok {
		return ask.ConfirmSensitive(summary, preview)
	}
	return h.Confirmer.ConfirmForced(summary, preview)
}

func (h *replServiceHint) ConfirmRunWritten(summary, preview string) (interaction.Decision, string, error) {
	if ask, ok := h.Confirmer.(interface {
		ConfirmRunWritten(summary, preview string) (interaction.Decision, string, error)
	}); ok {
		return ask.ConfirmRunWritten(summary, preview)
	}
	return interaction.Reject, "", nil
}

func (h *replServiceHint) AskQuestion(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	if ask, ok := h.Confirmer.(agent.QuestionAsker); ok {
		return ask.AskQuestion(ctx, q)
	}
	return interaction.Answer{}, agent.ErrNobodyToAsk
}

func (h *replServiceHint) WatchCheck(ctx context.Context, command string) bool {
	if w, ok := h.Confirmer.(agent.CheckWatcher); ok {
		return w.WatchCheck(ctx, command)
	}
	return false
}

// OnAsked implements interaction.Watched.
func (h *replServiceHint) OnAsked(fn func(interaction.Asked)) {
	if w, ok := h.Confirmer.(interaction.Watched); ok {
		w.OnAsked(fn)
	}
}

// ConfirmPlan passes on the question about a plan.
func (h *replServiceHint) ConfirmPlan(summary, preview string) (interaction.Decision, string, error) {
	if ask, ok := h.Confirmer.(interface {
		ConfirmPlan(summary, preview string) (interaction.Decision, string, error)
	}); ok {
		return ask.ConfirmPlan(summary, preview)
	}
	return h.Confirmer.Confirm(summary, preview)
}
