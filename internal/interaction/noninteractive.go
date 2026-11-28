package interaction

import "context"

// NonInteractive answers without a user. It is the headless adapter: with
// --yes every question is approved, and without it every question is refused.
// This is exactly what one-shot runs do today for remote and private MCP use:
// --yes allows, a non-interactive run refuses.
type NonInteractive struct {
	Yes bool
}

// NewNonInteractive returns a headless interactor for one run.
func NewNonInteractive(yes bool) NonInteractive { return NonInteractive{Yes: yes} }

// Ask answers approve or reject. It never cancels and never fails. A question
// that is never auto-answerable (the code-running write) is always refused,
// even with --yes: a non-interactive run cannot confirm it.
func (n NonInteractive) Ask(_ context.Context, q Question) (Answer, error) {
	if q.NeverAutoAnswered() {
		return Answer{Choice: ChoiceReject}, nil
	}
	if n.Yes {
		return Answer{Choice: ChoiceApprove}, nil
	}
	return Answer{Choice: ChoiceReject}, nil
}
