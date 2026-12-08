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
)

// rateTraceServer answers 429 with Retry-After: 1 to the first n requests,
// then 200.
func rateTraceServer(t *testing.T, n int) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = io.WriteString(w, `{"data":[{"id":"m","max_model_len":8192}]}`)
			return
		}
		mu.Lock()
		hits++
		limited := hits <= n
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if limited {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"message":"rate limited"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":2,"completion_tokens":1}}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func tracedCall(t *testing.T, limited int) CallTrace {
	t.Helper()
	srv := rateTraceServer(t, limited)
	c := New(srv.URL+"/v1", "m")
	c.PinContext(8192)
	c.SetRetry(0, time.Millisecond)
	c.rateWait = func(time.Duration) {}
	var got []CallTrace
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := c.Complete(ctx, []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{Trace: func(ct CallTrace) { got = append(got, ct) }})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("%d traces, want one for the call", len(got))
	}
	return got[0]
}

// TestTwoRateLimitsGiveTwoWaitsInTheCallTrace: a call met by two 429s carries
// one wait per 429, with the attempt number and the Retry-After value.
func TestTwoRateLimitsGiveTwoWaitsInTheCallTrace(t *testing.T) {
	ct := tracedCall(t, 2)
	if len(ct.RateLimits) != 2 {
		t.Fatalf("rate limit waits %+v, want two", ct.RateLimits)
	}
	for i, w := range ct.RateLimits {
		if w.Attempt != i+1 || w.RetryAfterS != 1 || w.WaitedMS < 0 {
			t.Fatalf("wait %d: %+v", i, w)
		}
	}
}

// TestNormalCallHasNoRateLimitWaits: a call with no 429 carries none.
func TestNormalCallHasNoRateLimitWaits(t *testing.T) {
	if ct := tracedCall(t, 0); ct.RateLimits != nil {
		t.Fatalf("rate limit waits %+v on a normal call", ct.RateLimits)
	}
}
