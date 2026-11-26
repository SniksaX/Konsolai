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
}

// NewLLMPolicy creates empty policy memory.
func NewLLMPolicy() *LLMPolicy {
	return &LLMPolicy{
		rateLimit: map[string]struct{}{},
		forcedOff: map[string]struct{}{},
		reasoning: map[string]string{},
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

// Reset forgets every llm policy memory.
func (p *LLMPolicy) Reset() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.rateLimit = map[string]struct{}{}
	p.forcedOff = map[string]struct{}{}
	p.reasoning = map[string]string{}
	p.mu.Unlock()
}
