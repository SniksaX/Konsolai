package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/corestate"
)

// gateServer answers every chat request only after the test releases it, and
// records the highest number of requests in flight at once.
type gateServer struct {
	mu      sync.Mutex
	cur     int
	max     int
	entered chan struct{}
	release chan struct{}
}

func newGateServer(t *testing.T, n int) (*gateServer, string) {
	t.Helper()
	g := &gateServer{entered: make(chan struct{}, n), release: make(chan struct{}, n)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Reading the body lets the server notice a client that hangs up.
		_, _ = io.Copy(io.Discard, r.Body)
		g.mu.Lock()
		g.cur++
		if g.cur > g.max {
			g.max = g.cur
		}
		g.mu.Unlock()
		g.entered <- struct{}{}
		select {
		case <-g.release:
		case <-r.Context().Done():
		}
		g.mu.Lock()
		g.cur--
		g.mu.Unlock()
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	t.Cleanup(srv.Close)
	return g, srv.URL + "/v1"
}

func gateClient(url string, rt *corestate.Runtime, n int) *Client {
	c := New(url, "m")
	c.PinContext(8192)
	c.SetRetry(0, time.Millisecond)
	c.SetRuntime(rt)
	c.SetConcurrency(n)
	return c
}

func chatOnce(ctx context.Context, c *Client) error {
	_, _, err := c.Complete(ctx, []Message{{Role: RoleUser, Content: "go"}}, nil, ChatOptions{})
	return err
}

func TestLimiterNeverExceedsLimit(t *testing.T) {
	const callers, limit = 6, 2
	g, url := newGateServer(t, callers)
	c := gateClient(url, corestate.New(corestate.Options{}), limit)
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		go func() { errs <- chatOnce(context.Background(), c) }()
	}
	// Two requests enter; every release lets exactly one more in.
	for i := 0; i < limit; i++ {
		<-g.entered
	}
	for i := limit; i < callers; i++ {
		g.release <- struct{}{}
		<-g.entered
	}
	for i := 0; i < limit; i++ {
		g.release <- struct{}{}
	}
	for i := 0; i < callers; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("call: %v", err)
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.max > limit {
		t.Fatalf("%d requests in flight, limit %d", g.max, limit)
	}
	if got := c.limiter().InUse(); got != 0 {
		t.Fatalf("slots still held: %d", got)
	}
}

func TestLimiterCancelledContextReleasesSlot(t *testing.T) {
	g, url := newGateServer(t, 4)
	c := gateClient(url, corestate.New(corestate.Options{}), 1)
	first := make(chan error, 1)
	go func() { first <- chatOnce(context.Background(), c) }()
	<-g.entered
	// A waiter whose context is cancelled gives up without a slot.
	ctx, cancel := context.WithCancel(context.Background())
	waiter := make(chan error, 1)
	go func() { waiter <- chatOnce(ctx, c) }()
	cancel()
	if err := <-waiter; !errors.Is(err, context.Canceled) {
		t.Fatalf("waiter err = %v", err)
	}
	g.release <- struct{}{}
	if err := <-first; err != nil {
		t.Fatalf("first: %v", err)
	}
	// A request cancelled while it runs releases its slot too.
	ctx2, cancel2 := context.WithCancel(context.Background())
	running := make(chan error, 1)
	go func() { running <- chatOnce(ctx2, c) }()
	<-g.entered
	cancel2()
	if err := <-running; err == nil {
		t.Fatal("cancelled request succeeded")
	}
	if got := c.limiter().InUse(); got != 0 {
		t.Fatalf("slots still held after cancel: %d", got)
	}
	last := make(chan error, 1)
	go func() { last <- chatOnce(context.Background(), c) }()
	<-g.entered
	g.release <- struct{}{}
	if err := <-last; err != nil {
		t.Fatalf("after cancel: %v", err)
	}
}

func TestLimiterSharedByClientsOfOneEndpoint(t *testing.T) {
	g, url := newGateServer(t, 4)
	rt := corestate.New(corestate.Options{})
	a := gateClient(url, rt, 1)
	b := gateClient(url, rt, 1)
	if a.limiter() != b.limiter() {
		t.Fatal("two clients of one endpoint have two limiters")
	}
	if a.httpClient() != b.httpClient() || a.httpClient() == a.http {
		t.Fatal("clients of one endpoint do not share one HTTP client")
	}
	first := make(chan error, 1)
	go func() { first <- chatOnce(context.Background(), a) }()
	<-g.entered
	// b waits for a's slot: its request cannot enter while a holds it.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := chatOnce(ctx, b); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("b err = %v, want to wait for the shared slot", err)
	}
	g.release <- struct{}{}
	if err := <-first; err != nil {
		t.Fatalf("a: %v", err)
	}
}

func TestNoLimiterWhenAgentsDisabled(t *testing.T) {
	const callers = 3
	g, url := newGateServer(t, callers)
	c := gateClient(url, corestate.New(corestate.Options{}), 0)
	if c.limiter() != nil {
		t.Fatal("limiter set with concurrency 0")
	}
	if c.httpClient() != c.http {
		t.Fatal("shared HTTP client used with concurrency 0")
	}
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		go func() { errs <- chatOnce(context.Background(), c) }()
	}
	// All three are in flight together: nothing limits them.
	for i := 0; i < callers; i++ {
		<-g.entered
	}
	for i := 0; i < callers; i++ {
		g.release <- struct{}{}
	}
	for i := 0; i < callers; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("call: %v", err)
		}
	}
}

func TestLimiterRateLimitBackoffAndRecovery(t *testing.T) {
	var mu sync.Mutex
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		n := hits
		mu.Unlock()
		if n <= 5 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"message":"rate limited"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	t.Cleanup(srv.Close)
	c := gateClient(srv.URL+"/v1", corestate.New(corestate.Options{}), 3)
	c.jitter = func(time.Duration) time.Duration { return 0 }
	var wmu sync.Mutex
	var waits []time.Duration
	c.SetRateLimitHandlers(func(d time.Duration) {
		wmu.Lock()
		waits = append(waits, d)
		wmu.Unlock()
	}, nil)
	const callers = 5
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		go func() { errs <- chatOnce(context.Background(), c) }()
	}
	for i := 0; i < callers; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("caller: %v", err)
		}
	}
	lim := c.limiter()
	// Five 429s halved the limit to 1; five successes in a row grew it to 2.
	if got := lim.Limit(); got != 2 {
		t.Fatalf("limit after the 429 burst = %d, want 2", got)
	}
	wmu.Lock()
	if len(waits) != 5 {
		t.Fatalf("waits %v, want one per 429", waits)
	}
	for _, d := range waits {
		if d != time.Second {
			t.Fatalf("wait %s does not honor Retry-After", d)
		}
	}
	wmu.Unlock()
	for i := 0; i < 2*corestate.LimiterRegrowAfter; i++ {
		if err := chatOnce(context.Background(), c); err != nil {
			t.Fatalf("call: %v", err)
		}
	}
	if got := lim.Limit(); got != 3 {
		t.Fatalf("limit after recovery = %d, want the maximum 3", got)
	}
	if strings.TrimSpace(srv.URL) == "" {
		t.Fatal("no server")
	}
}

func TestRateBackoffDoublesWithoutRetryAfter(t *testing.T) {
	c := New("http://127.0.0.1:1/v1", "m")
	c.SetRetry(0, 100*time.Millisecond)
	c.jitter = func(max time.Duration) time.Duration { return max }
	if got := c.rateBackoff(0, 1); got != 150*time.Millisecond {
		t.Fatalf("k=1: %s", got)
	}
	if got := c.rateBackoff(0, 3); got != 450*time.Millisecond {
		t.Fatalf("k=3: %s", got)
	}
	if got := c.rateBackoff(2, 2); got != 2*time.Second+50*time.Millisecond {
		t.Fatalf("retry-after: %s", got)
	}
}
