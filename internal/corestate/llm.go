package corestate

import "sync"

// LLMPolicy is the per-runtime llm memory that changes a request: which
// endpoint+model pairs rejected a forced tool_choice, which need a named
// reasoning_effort value, and which already took their one short 429 wait.
// Clients attached to the same Runtime share it; a client without a Runtime
// keeps a private policy, so two clients never share a downgrade by accident.
//
// Keys are opaque strings built by the caller (llm uses baseURL+"\x00"+model).
type LLMPolicy struct {
	mu        sync.Mutex
	rateLimit map[string]struct{}
	forcedOff map[string]struct{}
	reasoning map[string]string
	// reasons marks the models seen spending an output budget on reasoning.
	reasons map[string]struct{}
	// wantsReasoning marks the models that want the reasoning field on every
	// earlier answer, also on those that have no reasoning.
	wantsReasoning map[string]struct{}
	// alwaysThinks marks the models that cannot be told not to think.
	alwaysThinks map[string]struct{}
	// maxOutput is the largest output cap that a provider accepts, once it refused one.
	maxOutput map[string]int
	// limiters and shared hold the per-endpoint request limiters and shared
	// values (the llm package keeps one HTTP client per endpoint there). They
	// exist only while agents are enabled and are never reset: a limiter
	// counts requests that are still running.
	limiters map[string]*Limiter
	shared   map[string]any
}

// NewLLMPolicy creates empty policy memory.
func NewLLMPolicy() *LLMPolicy {
	return &LLMPolicy{
		rateLimit: map[string]struct{}{},
		forcedOff: map[string]struct{}{},
		reasoning: map[string]string{},
		reasons:   map[string]struct{}{},

		alwaysThinks:   map[string]struct{}{},
		wantsReasoning: map[string]struct{}{},
		maxOutput:      map[string]int{},
	}
}

// RateLimited reports whether a 429 wait was already taken for the key.
func (p *LLMPolicy) RateLimited(key string) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.rateLimit[key]
	return ok
}

// MarkRateLimited records the one short wait. It reports false when the key was
// already marked, so the caller never waits twice.
func (p *LLMPolicy) MarkRateLimited(key string) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.rateLimit[key]; ok {
		return false
	}
	p.rateLimit[key] = struct{}{}
	return true
}

// ForcedToolChoiceOff reports whether a forced tool_choice was rejected for
// the key earlier in this runtime.
func (p *LLMPolicy) ForcedToolChoiceOff(key string) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.forcedOff[key]
	return ok
}

// DisableForcedToolChoice records the downgrade. It reports false when the key
// was already downgraded.
func (p *LLMPolicy) DisableForcedToolChoice(key string) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.forcedOff[key]; ok {
		return false
	}
	p.forcedOff[key] = struct{}{}
	return true
}

// ReasoningFallback returns the value a provider named for a tools request.
func (p *LLMPolicy) ReasoningFallback(key string) (string, bool) {
	if p == nil {
		return "", false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok := p.reasoning[key]
	return v, ok
}

// SetReasoningFallback records the named value. It reports false when the key
// already has one.
func (p *LLMPolicy) SetReasoningFallback(key, value string) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.reasoning[key]; ok {
		return false
	}
	p.reasoning[key] = value
	return true
}

// Reasons reports whether the key's model was seen reasoning by default.
func (p *LLMPolicy) Reasons(key string) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.reasons[key]
	return ok
}

// MarkReasons records that the key's model reasons by default.
func (p *LLMPolicy) MarkReasons(key string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reasons[key] = struct{}{}
}

// WantsReasoning reports whether the key's provider asked for the reasoning field
// on every earlier answer.
func (p *LLMPolicy) WantsReasoning(key string) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.wantsReasoning[key]
	return ok
}

// MarkWantsReasoning records that, and reports whether it is new.
func (p *LLMPolicy) MarkWantsReasoning(key string) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, known := p.wantsReasoning[key]
	p.wantsReasoning[key] = struct{}{}
	return !known
}

// AlwaysThinks reports whether the key's model refused or ignored the word not
// to think.
func (p *LLMPolicy) AlwaysThinks(key string) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.alwaysThinks[key]
	return ok
}

// MarkAlwaysThinks records that the key's model cannot be told not to think.
func (p *LLMPolicy) MarkAlwaysThinks(key string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.alwaysThinks[key] = struct{}{}
}

// MaxOutput is the largest output cap that the key's provider accepts, or 0 when
// it never refused one.
func (p *LLMPolicy) MaxOutput(key string) int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.maxOutput[key]
}

// LowerMaxOutput records a smaller cap. It reports false when the key already
// has one that is as small, so a caller never tries the same cap twice.
func (p *LLMPolicy) LowerMaxOutput(key string, tokens int) bool {
	if p == nil || tokens <= 0 {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if known := p.maxOutput[key]; known > 0 && known <= tokens {
		return false
	}
	p.maxOutput[key] = tokens
	return true
}

// Reset forgets every llm policy memory.
func (p *LLMPolicy) Reset() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.rateLimit = map[string]struct{}{}
	p.forcedOff = map[string]struct{}{}
	p.reasoning = map[string]string{}
	p.reasons = map[string]struct{}{}
	p.alwaysThinks = map[string]struct{}{}
	p.wantsReasoning = map[string]struct{}{}
	p.maxOutput = map[string]int{}
	p.mu.Unlock()
}

// Limiter returns the request limiter for an endpoint key, creating it with
// max slots. An existing limiter takes max as its new maximum, so a /set change
// applies to the next request.
func (p *LLMPolicy) Limiter(key string, max int) *Limiter {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.limiters == nil {
		p.limiters = map[string]*Limiter{}
	}
	l, ok := p.limiters[key]
	if !ok {
		l = NewLimiter(max)
		p.limiters[key] = l
		return l
	}
	if l.Max() != max {
		l.SetMax(max)
	}
	return l
}

// Shared returns the value stored for key, creating it with mk on first use.
// Every client attached to this policy gets the same value.
func (p *LLMPolicy) Shared(key string, mk func() any) any {
	if p == nil {
		return mk()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.shared == nil {
		p.shared = map[string]any{}
	}
	v, ok := p.shared[key]
	if !ok {
		v = mk()
		p.shared[key] = v
	}
	return v
}
