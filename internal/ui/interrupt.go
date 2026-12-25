package ui

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"time"
)

// Ctrl+C stops the turn, except while the last check runs: then it skips the
// check only. Several places listen for the signal, so the first one that asks
// uses the skip up and the others hear that it was one.
var interrupt struct {
	mu   sync.Mutex
	skip func()
	at   time.Time
	// ended is when a check ended before a Ctrl+C came.
	ended time.Time
	// began is when the newest InterruptContext began, and presses counts the
	// Ctrl+C since then.
	began   time.Time
	presses int
}

// sameInterrupt is how far apart two listeners can hear one signal.
const sameInterrupt = 300 * time.Millisecond

// lateSkip is how long after the check a Ctrl+C is still meant for it. It would
// otherwise throw away the work of the turn.
const lateSkip = time.Second

// SkipOnInterrupt lets the next Ctrl+C call skip instead of stopping the turn,
// until release is called.
func SkipOnInterrupt(skip func()) (release func()) {
	interrupt.mu.Lock()
	defer interrupt.mu.Unlock()
	interrupt.skip = skip
	return func() {
		interrupt.mu.Lock()
		defer interrupt.mu.Unlock()
		if interrupt.skip != nil {
			interrupt.skip, interrupt.ended = nil, time.Now()
		}
	}
}

// checkJustEnded reports that a Ctrl+C can still be meant for the check.
func checkJustEnded() bool {
	interrupt.mu.Lock()
	defer interrupt.mu.Unlock()
	return time.Since(interrupt.at) < lateSkip || time.Since(interrupt.ended) < lateSkip
}

// InterruptSkips reports that this Ctrl+C belongs to SkipOnInterrupt. Every
// listener must ask before it stops anything.
func InterruptSkips() bool {
	interrupt.mu.Lock()
	defer interrupt.mu.Unlock()
	if interrupt.skip != nil {
		interrupt.skip()
		interrupt.skip, interrupt.at = nil, time.Now()
		return true
	}
	return time.Since(interrupt.at) < sameInterrupt || time.Since(interrupt.ended) < lateSkip
}

// SecondInterrupt counts one Ctrl+C that is no skip. It reports true when the
// work did not end after the one before. A turn that goes on after a stop begins
// a new InterruptContext, and that Ctrl+C can be heard here after it.
func SecondInterrupt() bool {
	interrupt.mu.Lock()
	defer interrupt.mu.Unlock()
	if time.Since(interrupt.began) < sameInterrupt {
		return false
	}
	interrupt.presses++
	return interrupt.presses >= 2
}

// InterruptContext is signal.NotifyContext for Ctrl+C that respects
// SkipOnInterrupt.
func InterruptContext(parent context.Context) (context.Context, context.CancelFunc) {
	interrupt.mu.Lock()
	interrupt.began, interrupt.presses = time.Now(), 0
	interrupt.mu.Unlock()
	ctx, cancel := context.WithCancel(parent)
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	go func() {
		defer signal.Stop(ch)
		for {
			select {
			case <-ch:
				if !InterruptSkips() {
					cancel()
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return ctx, cancel
}
