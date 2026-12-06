package corestate

import (
	"context"
	"sync"
)

// LimiterRegrowAfter is the run of successful requests after which a shrunk
// limit grows back by one slot.
const LimiterRegrowAfter = 5

// Limiter caps the concurrent requests to one model endpoint. Its effective
// limit starts at the configured maximum, is halved (never below 1) on a rate
// limit or a timeout, and grows back by one after LimiterRegrowAfter successes
// in a row, never above the maximum. It is only used while agents are enabled;
// a client without a limiter keeps the v0.7.5 request path.
type Limiter struct {
	mu     sync.Mutex
	max    int
	limit  int
	inUse  int
	streak int
	wake   chan struct{}
}

// NewLimiter returns a limiter whose limit and maximum are max (at least 1).
func NewLimiter(max int) *Limiter {
	if max < 1 {
		max = 1
	}
	return &Limiter{max: max, limit: max, wake: make(chan struct{})}
}

// broadcast wakes every waiter; the caller holds mu.
func (l *Limiter) broadcast() {
	close(l.wake)
	l.wake = make(chan struct{})
}

// Acquire takes one slot. It blocks until a slot is free or ctx ends, and then
// returns the context's error without holding a slot.
func (l *Limiter) Acquire(ctx context.Context) error {
	for {
		l.mu.Lock()
		if l.inUse < l.limit {
			l.inUse++
			l.mu.Unlock()
			return nil
		}
		wake := l.wake
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wake:
		}
	}
}

// Release gives back one slot taken by Acquire.
func (l *Limiter) Release() {
	l.mu.Lock()
	if l.inUse > 0 {
		l.inUse--
	}
	l.broadcast()
	l.mu.Unlock()
}

// Shrink halves the limit after a rate limit or a timeout (minimum 1).
func (l *Limiter) Shrink() {
	l.mu.Lock()
	l.limit /= 2
	if l.limit < 1 {
		l.limit = 1
	}
	l.streak = 0
	l.mu.Unlock()
}

// Success counts one successful request and regrows the limit by one after a
// run of LimiterRegrowAfter successes, never above the maximum.
func (l *Limiter) Success() {
	l.mu.Lock()
	l.streak++
	if l.streak >= LimiterRegrowAfter {
		l.streak = 0
		if l.limit < l.max {
			l.limit++
			l.broadcast()
		}
	}
	l.mu.Unlock()
}

// SetMax changes the configured maximum; the effective limit never exceeds it.
func (l *Limiter) SetMax(max int) {
	if max < 1 {
		max = 1
	}
	l.mu.Lock()
	grow := max > l.max && l.limit == l.max
	l.max = max
	if l.limit > max || grow {
		l.limit = max
	}
	l.broadcast()
	l.mu.Unlock()
}

// Limit is the current effective limit.
func (l *Limiter) Limit() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.limit
}

// Max is the configured maximum.
func (l *Limiter) Max() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.max
}

// InUse is the number of slots held right now.
func (l *Limiter) InUse() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inUse
}
