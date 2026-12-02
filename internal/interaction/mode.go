package interaction

// The per-turn page approval mode is mutable while a turn runs (G1). The web
// layer owns WHEN it changes (answering "Yes for all", or the session selector,
// both routed through the server), but the rule stays here in Policy: the mode
// only widens which ordinary questions auto-answer, and the never-auto kinds
// still always reach the transport. SetMode and the readers are mutex-protected
// against the turn goroutine's concurrent Ask calls, so a page switch can never
// race a question decision.

// SetMode switches the page approval mode of this policy: true for all_safe
// (auto-answer ordinary questions), false for ask. It is a no-op on a legacy
// terminal/headless policy (NewPolicy), whose approve-all is controlled by its
// own predicate. The next Ask call sees the new mode.
func (p *Policy) SetMode(enabled bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pageMode {
		p.allSafe = enabled
	}
}

// Mode reports the policy's current page approval mode (true = all_safe). It is
// false for a legacy terminal/headless policy.
func (p *Policy) Mode() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pageMode && p.allSafe
}

// AutoApprove reports whether this policy would currently auto-answer an
// ordinary question. It is a snapshot for diagnostics and tests: the next Ask
// call re-reads the mode, so a concurrent SetMode is observed safely.
func (p *Policy) AutoApprove() bool {
	if p == nil {
		return false
	}
	return p.auto()
}
