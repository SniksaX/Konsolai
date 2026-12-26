package interaction

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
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
	// approvalMode marks the page's "ask"/"all_safe" policy: unlike the
	// terminal/headless approve-all, a mode never auto-answers a consent
	// question (see approvalModeNeverAuto) and its mode can change while the
	// turn runs (SetMode in mode.go).
	approvalMode bool
	// pageMode marks the G1 mutable page policy created from an initial bool:
	// its mode lives in allSafe below. A policy created from the historical
	// predicate form (approvalMode true, pageMode false) keeps its predicate.
	pageMode bool
	// allSafe is the current page approval mode of a pageMode policy: true means
	// all_safe (auto-answer ordinary questions), false means ask.
	allSafe bool
	// asked gets each question after its answer, see OnAsked.
	asked func(Asked)
}

// NewPolicy wraps transport with an optional per-question auto-approve
// predicate. A nil predicate never auto-approves. This is the terminal and
// headless /yes policy: approve-all covers every kind except the never-auto
// code-running writes, including the remote and private-server consents.
func NewPolicy(autoApprove func() bool, transport Transport) *Policy {
	return &Policy{autoApprove: autoApprove, transport: transport, approved: map[Kind]bool{}}
}

// NewApprovalModePolicy is the page approval-mode policy behind
// interaction.NewInteractor: initial is the turn's starting mode (true means
// all_safe), so it answers the ordinary plan and per-action questions without
// the user but never a consent question. The mode stays mutable for the life of
// the turn through SetMode (mode.go), so the web layer can switch it when the
// session's mode changes mid-turn. RemoteConfirm and MCPPrivate always reach the
// transport (the maintainer named the remote confirmation; a private-server
// consent sends results off the machine too, so it follows the same rule), and
// NeverAutoAnswered still covers the code-running writes.
//
// The generic parameter keeps the historical predicate form compiling while the
// callers that predate G1 migrate: passing a func() bool still means "the page
// mode auto-approves when the predicate says so" (a fixed predicate, no
// SetMode), while passing a bool creates the mutable per-turn policy. This is
// internal API: the web entry always passes the bool.
func NewApprovalModePolicy[T bool | func() bool](initial T, transport Transport) *Policy {
	p := &Policy{transport: transport, approved: map[Kind]bool{}, approvalMode: true}
	switch mode := any(initial).(type) {
	case bool:
		p.pageMode = true
		p.allSafe = mode
	case func() bool:
		p.autoApprove = mode
	}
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
	// The clarifying question is never auto-answered: --yes, approve-all and
	// all_safe never pick an option for the user.
	if q.Kind != Clarify && !q.NeverAutoAnswered() && !(p.mode() && approvalModeNeverAuto(q)) && p.auto() {
		return Answer{Choice: ChoiceApprove}, nil
	}
	if p.transport == nil {
		if q.Kind == Clarify {
			return Answer{Choice: ChoiceSkip}, nil
		}
		return Answer{Choice: ChoiceReject}, nil
	}
	start := time.Now()
	ans, err := p.transport.Ask(ctx, q)
	p.Note(q, start, ans, err)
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
	defer p.mu.Unlock()
	if p.pageMode {
		return p.allSafe
	}
	fn := p.autoApprove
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

func (rejectTransport) Ask(_ context.Context, q Question) (Answer, error) {
	if q.Kind == Clarify {
		// Nobody can answer: the clarifying question is skipped, never
		// answered with an option.
		return Answer{Choice: ChoiceSkip}, nil
	}
	return Answer{Choice: ChoiceReject}, nil
}
