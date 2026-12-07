package llm

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/corestate"
)

// rateRepeatServer answers 429 to the first request of every distinct user
// text and 200 to its retry, so each call needs exactly one wait.
type rateRepeatServer struct {
	mu     sync.Mutex
	seen   map[string]int
	hits   int
	always bool
	header func() string
}

func newRateRepeatServer(t *testing.T) (*rateRepeatServer, *httptest.Server) {
	t.Helper()
	s := &rateRepeatServer{seen: map[string]int{}, header: func() string { return "1" }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = io.WriteString(w, `{"data":[{"id":"m","max_model_len":8192}]}`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		key := "other"
		for _, k := range []string{"turn-a", "turn-b", "call-1", "call-2", "call-3"} {
			if strings.Contains(string(raw), k) {
				key = k
			}
		}
		s.mu.Lock()
		s.hits++
		s.seen[key]++
		first := s.seen[key] == 1 || s.always
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if first {
			w.Header().Set("Retry-After", s.header())
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"message":"rate limited"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":2,"completion_tokens":1}}`)
	}))
	t.Cleanup(srv.Close)
	return s, srv
}

func newRepeatClient(srv *httptest.Server, rt *corestate.Runtime, waits *[]time.Duration, mu *sync.Mutex) *Client {
	c := New(srv.URL+"/v1", "m")
	c.PinContext(8192)
	c.SetRetry(0, time.Millisecond)
	if rt != nil {
		c.SetRuntime(rt)
	}
	c.rateWait = func(d time.Duration) {
		mu.Lock()
		*waits = append(*waits, d)
		mu.Unlock()
	}
	return c
}

func completeText(c *Client, text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := c.Complete(ctx, []Message{{Role: RoleUser, Content: text}}, nil, ChatOptions{})
	return err
}

// TestEveryCallInOneRuntimeWaitsForItsOwn429: three calls on one runtime, each
// met by a 429 first. Every call waits once and succeeds; a wait taken by an
// earlier call must not be remembered against a later one.
func TestEveryCallInOneRuntimeWaitsForItsOwn429(t *testing.T) {
	_, srv := newRateRepeatServer(t)
	var waits []time.Duration
	var mu sync.Mutex
	c := newRepeatClient(srv, corestate.New(corestate.Options{}), &waits, &mu)
	for _, text := range []string{"call-1", "call-2", "call-3"} {
		if err := completeText(c, text); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
	}
	if len(waits) != 3 {
		t.Fatalf("waits %v, want one per call", waits)
	}
}

// TestConcurrentTurnsDoNotSpendEachOthersWait: two turns share one runtime and
// both get a 429 first; both wait and both succeed.
func TestConcurrentTurnsDoNotSpendEachOthersWait(t *testing.T) {
	_, srv := newRateRepeatServer(t)
	rt := corestate.New(corestate.Options{})
	var waits []time.Duration
	var mu sync.Mutex
	a := newRepeatClient(srv, rt, &waits, &mu)
	b := newRepeatClient(srv, rt, &waits, &mu)
	errs := make(chan error, 2)
	go func() { errs <- completeText(a, "turn-a") }()
	go func() { errs <- completeText(b, "turn-b") }()
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("a concurrent turn failed: %v", err)
		}
	}
	if len(waits) != 2 {
		t.Fatalf("waits %v, want one per turn", waits)
	}
}

// TestRepeatedRateLimitIsBounded: a server that answers 429 forever ends the
// call after a few waits with the 429, never an endless loop.
func TestRepeatedRateLimitIsBounded(t *testing.T) {
	s, srv := newRateRepeatServer(t)
	s.always = true
	var waits []time.Duration
	var mu sync.Mutex
	c := newRepeatClient(srv, corestate.New(corestate.Options{}), &waits, &mu)
	err := completeText(c, "call-1")
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("want the 429 after the bounded retries, got %v", err)
	}
	if len(waits) != maxRateRetries || s.hits != maxRateRetries+1 {
		t.Fatalf("waits %d hits %d, want %d and %d", len(waits), s.hits, maxRateRetries, maxRateRetries+1)
	}
}

// TestRetryAfterHTTPDateIsHonoredAndCapped: an HTTP-date Retry-After is read as
// the seconds until that time; a date beyond the 15 s cap stops the call.
func TestRetryAfterHTTPDateIsHonoredAndCapped(t *testing.T) {
	s, srv := newRateRepeatServer(t)
	s.header = func() string { return time.Now().Add(4 * time.Second).UTC().Format(http.TimeFormat) }
	var waits []time.Duration
	var mu sync.Mutex
	c := newRepeatClient(srv, nil, &waits, &mu)
	if err := completeText(c, "call-1"); err != nil {
		t.Fatalf("http-date retry: %v", err)
	}
	if len(waits) != 1 || waits[0] < 2*time.Second || waits[0] > 5*time.Second {
		t.Fatalf("waits %v, want about 4s", waits)
	}

	s2, srv2 := newRateRepeatServer(t)
	s2.header = func() string { return time.Now().Add(2 * time.Minute).UTC().Format(http.TimeFormat) }
	var waits2 []time.Duration
	c2 := newRepeatClient(srv2, nil, &waits2, &mu)
	err := completeText(c2, "call-1")
	if err == nil || !strings.Contains(err.Error(), "too long") || len(waits2) != 0 {
		t.Fatalf("want too long with no wait, got %v waits %v", err, waits2)
	}
}
