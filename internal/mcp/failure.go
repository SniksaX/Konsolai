package mcp

import (
	"context"
	"fmt"
	"time"
)

const (
	// retryAfter is how long a server that did not answer is left alone, so that
	// it does not cost every message of the user the same wait again.
	retryAfter = 5 * time.Minute
	// slowAnswer is how long a caller must have waited in vain before its own
	// end counts against the server. A stop after a second says nothing.
	slowAnswer = 10 * time.Second
)

// failure is why a server is left alone, and until when.
type failure struct {
	until time.Time
	err   error
	// down says that it crashed again after its restart.
	down bool
}

// failing returns the failure that still counts, or nil. It takes no lock, so
// it also answers while another caller connects.
func (m *Manager) failing(st *serverState) *failure {
	if f := st.failed.Load(); f != nil && m.now().Before(f.until) {
		return f
	}
	return nil
}

// failed remembers that a server did not answer. began is when the wait for it
// started. A caller that gave up early leaves no trace.
func (m *Manager) failed(ctx context.Context, st *serverState, began time.Time, err error) {
	if ctx.Err() != nil && m.now().Sub(began) < min(slowAnswer, m.timeoutFor(st.spec)) {
		return
	}
	st.failed.Store(&failure{until: m.now().Add(retryAfter), err: err})
}

// Retry lets the next call try a server at once: the user asked for it.
func (m *Manager) Retry(name string) {
	st, err := m.lookup(name)
	if err != nil {
		return
	}
	if f := st.failed.Load(); f != nil {
		st.failed.CompareAndSwap(f, &failure{err: f.err, down: f.down})
	}
}

// Failing reports that a server did not answer and is left alone for now, and
// for how long. It never connects and never waits.
func (m *Manager) Failing(name string) (time.Duration, bool) {
	st, err := m.lookup(name)
	if err != nil {
		return 0, false
	}
	f := m.failing(st)
	if f == nil {
		return 0, false
	}
	return f.until.Sub(m.now()), true
}

// failureError is what a call gets while the server is left alone.
func (m *Manager) failureError(st *serverState, f *failure) error {
	if f.down {
		return fmt.Errorf("%w: server %q: %v", ErrServerDown, st.spec.Name, f.err)
	}
	return fmt.Errorf("no answer, the next try is in %s: %w", f.until.Sub(m.now()).Round(time.Second), f.err)
}
