package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/corestate"
)

func usageServer(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

type hookCount struct {
	mu     sync.Mutex
	usage  int
	calls  int
	policy int
}

func (h *hookCount) install(c *Client) {
	c.SetUsageHook(func(u Usage) {
		h.mu.Lock()
		h.usage += u.PromptTokens + u.CompletionTokens
		h.mu.Unlock()
	})
	c.SetCallObserver(func(CallInfo) {
		h.mu.Lock()
		h.calls++
		h.mu.Unlock()
	})
	c.SetPolicy(func() error {
		h.mu.Lock()
		h.policy++
		h.mu.Unlock()
		return nil
	})
}

func (h *hookCount) get() (int, int, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.usage, h.calls, h.policy
}

func TestChildClientsReportUsageSeparately(t *testing.T) {
	rt := corestate.New(corestate.Options{})
	parent := New(usageServer(t), "m")
	parent.PinContext(8192)
	parent.SetRetry(0, time.Millisecond)
	parent.SetRuntime(rt)
	parent.SetConcurrency(2)
	var ph, ah, bh hookCount
	ph.install(parent)
	a, b := parent.Child(), parent.Child()
	ah.install(a)
	bh.install(b)
	if a.limiter() != parent.limiter() || b.httpClient() != parent.httpClient() {
		t.Fatal("children do not share the parent's limiter and endpoint client")
	}
	if a.ModelID() != parent.ModelID() || a.ContextWindow() != parent.ContextWindow() {
		t.Fatal("child lost the parent's settings")
	}
	for i := 0; i < 2; i++ {
		if err := chatOnce(context.Background(), a); err != nil {
			t.Fatal(err)
		}
	}
	if err := chatOnce(context.Background(), b); err != nil {
		t.Fatal(err)
	}
	if u, c, p := ah.get(); u != 10 || c != 2 || p == 0 {
		t.Fatalf("child a hooks: usage %d calls %d policy %d", u, c, p)
	}
	if u, c, p := bh.get(); u != 5 || c != 1 || p == 0 {
		t.Fatalf("child b hooks: usage %d calls %d policy %d", u, c, p)
	}
	if u, c, p := ph.get(); u != 0 || c != 0 || p != 0 {
		t.Fatalf("parent hooks fired for a child: usage %d calls %d policy %d", u, c, p)
	}
}

func TestChildPolicyStopsOnlyThatChild(t *testing.T) {
	parent := New(usageServer(t), "m")
	parent.PinContext(8192)
	parent.SetRetry(0, time.Millisecond)
	stop := errors.New("budget reached")
	a, b := parent.Child(), parent.Child()
	a.SetPolicy(func() error { return stop })
	if err := chatOnce(context.Background(), a); !errors.Is(err, stop) {
		t.Fatalf("child a err = %v", err)
	}
	if err := chatOnce(context.Background(), b); err != nil {
		t.Fatalf("child b stopped by a's policy: %v", err)
	}
	if err := chatOnce(context.Background(), parent); err != nil {
		t.Fatalf("parent stopped by a child's policy: %v", err)
	}
}
