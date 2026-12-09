package llm

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestRateLimitHandlersConcurrent: handlers and observers are replaced while
// calls that hit a 429 are in flight (run with -race).
func TestRateLimitHandlersConcurrent(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1)%2 == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"message":"rate limited"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "m")
	c.PinContext(8192)
	c.SetRetry(0, 1)
	c.SetRateLimitHandlers(func(time.Duration) {}, func(int) {})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			child := c.Child()
			_, _, _ = child.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{})
		}()
		go func() {
			defer wg.Done()
			c.SetRateLimitHandlers(func(time.Duration) {}, func(int) {})
			c.SetRateLimitNotice(func(int) {})
			c.SetCallObserver(func(CallInfo) {})
		}()
	}
	wg.Wait()
}

// TestChildRateLimitNoticeIsItsOwn: a child's notice replaces only its own
// (the parent keeps printing its own line), and the injected wait is kept.
func TestChildRateLimitNoticeIsItsOwn(t *testing.T) {
	c, _ := newRateServer(t, http.StatusTooManyRequests, "1")
	var parentHits, childHits, waits atomic.Int32
	c.SetRateLimitHandlers(func(time.Duration) { waits.Add(1) }, func(int) { parentHits.Add(1) })
	child := c.Child()
	child.SetRateLimitNotice(func(int) { childHits.Add(1) })
	if _, _, err := child.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{}); err != nil {
		t.Fatal(err)
	}
	if childHits.Load() != 1 || parentHits.Load() != 0 || waits.Load() != 1 {
		t.Fatalf("child %d parent %d waits %d", childHits.Load(), parentHits.Load(), waits.Load())
	}
}
