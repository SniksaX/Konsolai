package interaction

import (
	"context"
	"errors"
	"io"
	"sync"
)

// Transport renders one question and reads one raw answer. It never
// auto-approves and never cancels on its own: the policy decides those.
type Transport interface {
	Ask(ctx context.Context, q Question) (Answer, error)
}

// Policy is the shared interaction policy around a transport: approve-all
// memory per question kind, the never-auto-answer rule, cancellation mapping
// and the non-interactive refusal. The terminal adapter and every other
// transport use it, so a web frontend cannot bypass a rule the terminal has.
type Policy struct {
	mu          sync.Mutex
	autoApprove func() bool
	transport   Transport
	approved    map[Kind]bool
	// approvalMode marks the page's "ask"/"all_safe" predicate: unlike the
	// terminal/headless approve-all, a mode never auto-answers a consent
	// question (see approvalModeNeverAuto).
	approvalMode bool
}

// NewPolicy wraps transport with an optional per-question auto-approve
// predicate. A nil predicate never auto-approves. This is the terminal and
// headless /yes policy: approve-all covers every kind except the never-auto
// code-running writes, including the remote and private-server consents.
func NewPolicy(autoApprove func() bool, transport Transport) *Policy {
	return &Policy{autoApprove: autoApprove, transport: transport, approved: map[Kind]bool{}}
}

// NewApprovalModePolicy is the page approval-mode policy behind
// interaction.NewInteractor: the predicate means "all_safe", so it answers the
// ordinary plan and per-action questions without the user but never a consent
// question. RemoteConfirm and MCPPrivate always reach the transport (the
// maintainer named the remote confirmation; a private-server consent sends
// results off the machine too, so it follows the same rule), and
// NeverAutoAnswered still covers the code-running writes.
func NewApprovalModePolicy(autoApprove func() bool, transport Transport) *Policy {
	p := NewPolicy(autoApprove, transport)
	p.approvalMode = true
	return p
}

// approvalModeNeverAuto reports whether the page approval mode must ask this
// question itself: the consent kinds are never answered by "all_safe".
func approvalModeNeverAuto(q Question) bool {
	switch q.Kind {
	case RemoteConfirm, MCPPrivate:
		return true
	default:
		return false
	}
}

// Ask applies the shared rules then delegates to the transport.
func (p *Policy) Ask(ctx context.Context, q Question) (Answer, error) {
	if p == nil {
		return Answer{Choice: ChoiceReject}, nil
	}
	if err := ctx.Err(); err != nil {
		return Answer{}, err
	}
	if !q.NeverAutoAnswered() && !(p.mode() && approvalModeNeverAuto(q)) && p.auto() {
		return Answer{Choice: ChoiceApprove}, nil
	}
	if p.transport == nil {
		return Answer{Choice: ChoiceReject}, nil
	}
	ans, err := p.transport.Ask(ctx, q)
	if err != nil {
		if cancelled(err) {
			return Answer{Cancelled: true}, nil
		}
		return Answer{}, err
	}
	if ans.Choice == ChoiceApproveAll {
		p.markApproved(q.Kind)
	}
	return ans, nil
}

// mode reports whether this policy is the page approval mode (not /yes).
func (p *Policy) mode() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.approvalMode
}

func (p *Policy) auto() bool {
	p.mu.Lock()
	fn := p.autoApprove
	p.mu.Unlock()
	return fn != nil && fn()
}

func (p *Policy) markApproved(k Kind) {
	p.mu.Lock()
	p.approved[k] = true
	p.mu.Unlock()
}

// ApprovedAll reports whether the user chose "approve the rest" for one kind.
func (p *Policy) ApprovedAll(k Kind) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.approved[k]
}

// ResetAll clears the remembered approve-all answers (per command invocation
// in the terminal).
func (p *Policy) ResetAll() {
	p.mu.Lock()
	p.approved = map[Kind]bool{}
	p.mu.Unlock()
}

// SetAutoApprove replaces the predicate; commands use it when /yes changes.
func (p *Policy) SetAutoApprove(fn func() bool) {
	p.mu.Lock()
	p.autoApprove = fn
	p.mu.Unlock()
}

func cancelled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, io.EOF)
}

// rejectTransport refuses every question. It is the non-interactive frontend.
type rejectTransport struct{}

func (rejectTransport) Ask(context.Context, Question) (Answer, error) {
	return Answer{Choice: ChoiceReject}, nil
}
