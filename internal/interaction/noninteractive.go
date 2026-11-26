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

// Ask answers approve or reject. It never cancels and never fails.
func (n NonInteractive) Ask(context.Context, Question) (Answer, error) {
	if n.Yes {
		return Answer{Choice: ChoiceApprove}, nil
	}
	return Answer{Choice: ChoiceReject}, nil
}
