package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	exited  chan struct{}
}

func newGateServer(t *testing.T, n int) (*gateServer, string) {
	t.Helper()
	g := &gateServer{entered: make(chan struct{}, n), release: make(chan struct{}, n), exited: make(chan struct{}, n)}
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
		g.exited <- struct{}{}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	t.Cleanup(srv.Close)
	return g, srv.URL + "/v1"
}

// recv waits for one value, failing the test instead of hanging forever.
func recv[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(30 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
		var zero T
		return zero
	}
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
	recv(t, g.entered, "the first request")
	// A waiter whose context is cancelled gives up without a slot.
	ctx, cancel := context.WithCancel(context.Background())
	waiter := make(chan error, 1)
	go func() { waiter <- chatOnce(ctx, c) }()
	cancel()
	if err := recv(t, waiter, "the cancelled waiter"); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiter err = %v", err)
	}
	g.release <- struct{}{}
	if err := recv(t, first, "the first result"); err != nil {
		t.Fatalf("first: %v", err)
	}
	// A request cancelled while it runs releases its slot too.
	ctx2, cancel2 := context.WithCancel(context.Background())
	running := make(chan error, 1)
	go func() { running <- chatOnce(ctx2, c) }()
	recv(t, g.entered, "the running request")
	cancel2()
	if err := recv(t, running, "the cancelled request"); err == nil {
		t.Fatal("cancelled request succeeded")
	}
	// Free the server side of the cancelled request whether or not it noticed
	// the hang-up, wait until its handler is gone, and drop the release token
	// if the handler left through the hang-up instead.
	g.release <- struct{}{}
	drain(t, g)
	if got := c.limiter().InUse(); got != 0 {
		t.Fatalf("slots still held after cancel: %d", got)
	}
	last := make(chan error, 1)
	go func() { last <- chatOnce(context.Background(), c) }()
	recv(t, g.entered, "the request after the cancel")
	g.release <- struct{}{}
	if err := recv(t, last, "the result after the cancel"); err != nil {
		t.Fatalf("after cancel: %v", err)
	}
}

// drain waits for every handler that entered to exit and empties the release
// channel, so the next request starts from a known state.
func drain(t *testing.T, g *gateServer) {
	t.Helper()
	for {
		g.mu.Lock()
		cur := g.cur
		g.mu.Unlock()
		if cur == 0 {
			break
		}
		recv(t, g.exited, "a handler to exit")
	}
	for {
		select {
		case <-g.release:
		default:
			return
		}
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
	// Every caller's first request is refused with 429 and its retry succeeds,
	// so each caller sees exactly one 429 whatever the interleaving.
	var mu sync.Mutex
	seen := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		first := !seen[string(body)]
		seen[string(body)] = true
		mu.Unlock()
		if first {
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
	call := func(text string) error {
		_, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: text}}, nil, ChatOptions{})
		return err
	}
	const callers = 5
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		text := "caller " + strconv.Itoa(i)
		go func() { errs <- call(text) }()
	}
	for i := 0; i < callers; i++ {
		if err := recv(t, errs, "a caller"); err != nil {
			t.Fatalf("caller: %v", err)
		}
	}
	lim := c.limiter()
	// The first 429 halved the limit from 3 to 1; five successes can regrow it
	// by one at most, so it is still below the maximum.
	if got := lim.Limit(); got < 1 || got > 2 {
		t.Fatalf("limit after the 429 burst = %d, want 1 or 2", got)
	}
	wmu.Lock()
	if len(waits) != callers {
		t.Fatalf("waits %v, want one per 429", waits)
	}
	for _, d := range waits {
		if d != time.Second {
			t.Fatalf("wait %s does not honor Retry-After", d)
		}
	}
	wmu.Unlock()
	// Ten successes in a row bring it back to the maximum and never above.
	for i := 0; i < 3*corestate.LimiterRegrowAfter; i++ {
		if err := call("caller " + strconv.Itoa(i%callers)); err != nil {
			t.Fatalf("call: %v", err)
		}
	}
	if got := lim.Limit(); got != 3 {
		t.Fatalf("limit after recovery = %d, want the maximum 3", got)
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
