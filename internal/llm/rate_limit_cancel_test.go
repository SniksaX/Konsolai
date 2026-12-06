package llm

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

// TestRateLimitWaitStopsOnCancel: the short 429 wait returns as soon as the
// context is cancelled instead of sleeping the whole Retry-After.
func TestRateLimitWaitStopsOnCancel(t *testing.T) {
	c, rs := newRateServer(t, http.StatusTooManyRequests, "10")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The notice fires right before the wait starts; cancelling there means the
	// wait must see a cancelled context.
	c.SetRateLimitHandlers(nil, func(int) { cancel() })
	start := time.Now()
	_, _, err := c.Complete(ctx, []Message{{Role: RoleUser, Content: "go"}}, nil, ChatOptions{})
	elapsed := time.Since(start)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if elapsed >= 5*time.Second {
		t.Fatalf("wait ignored the cancelled context: %s", elapsed)
	}
	rs.mu.Lock()
	hits := rs.hits
	rs.mu.Unlock()
	if hits != 1 {
		t.Fatalf("hits %d, want 1 (no retry after cancel)", hits)
	}
}
