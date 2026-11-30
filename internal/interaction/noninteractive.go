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

// Ask answers approve or reject through the shared policy. It never cancels
// and never fails. A question that is never auto-answerable (the code-running
// write) is always refused, even with --yes: the policy sends it to the
// rejecting transport.
func (n NonInteractive) Ask(ctx context.Context, q Question) (Answer, error) {
	return NewPolicy(func() bool { return n.Yes }, rejectTransport{}).Ask(ctx, q)
}
