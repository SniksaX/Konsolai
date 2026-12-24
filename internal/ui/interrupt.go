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
}

// sameInterrupt is how far apart two listeners can hear one signal.
const sameInterrupt = 300 * time.Millisecond

// SkipOnInterrupt lets the next Ctrl+C call skip instead of stopping the turn,
// until release is called.
func SkipOnInterrupt(skip func()) (release func()) {
	interrupt.mu.Lock()
	defer interrupt.mu.Unlock()
	interrupt.skip = skip
	return func() {
		interrupt.mu.Lock()
		defer interrupt.mu.Unlock()
		interrupt.skip = nil
	}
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
	return time.Since(interrupt.at) < sameInterrupt
}

// InterruptContext is signal.NotifyContext for Ctrl+C that respects
// SkipOnInterrupt.
func InterruptContext(parent context.Context) (context.Context, context.CancelFunc) {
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
