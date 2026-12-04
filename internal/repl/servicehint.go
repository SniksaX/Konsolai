package repl

import (
	"context"
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/agent"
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
