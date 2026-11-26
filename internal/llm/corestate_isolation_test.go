package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/corestate"
)

// isoChoiceServer is a strict thinking-mode provider: any tool_choice other
// than an omitted field is a 400. It records every choice it saw.
type isoChoiceServer struct {
	mu      sync.Mutex
	choices []string
}

func newIsoChoiceServer(t *testing.T) (*isoChoiceServer, *httptest.Server) {
	t.Helper()
	s := &isoChoiceServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "deepseek-flash", "max_model_len": 8192}}})
			return
		}
		var body struct {
			ToolChoice json.RawMessage `json:"tool_choice"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		choice := strings.TrimSpace(string(body.ToolChoice))
		s.mu.Lock()
		s.choices = append(s.choices, choice)
		s.mu.Unlock()
		if choice != "" && choice != `"auto"` {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"Thinking mode does not support this tool_choice"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	t.Cleanup(srv.Close)
	return s, srv
}

func isoClient(t *testing.T, endpoint string, rt *corestate.Runtime) *Client {
	t.Helper()
	c := New(endpoint+"/v1", "deepseek-flash")
	c.PinContext(8192)
	c.SetRetry(0, time.Millisecond)
	if rt != nil {
		c.SetRuntime(rt)
	}
	return c
}

func isoComplete(t *testing.T, c *Client, choice string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := c.Complete(ctx, []Message{{Role: RoleUser, Content: "go"}}, toolSpecForTest("propose_plan"), ChatOptions{ToolChoice: choice}); err != nil {
		t.Fatalf("complete: %v", err)
	}
}

// TestRuntimeScopedToolChoiceIsolation pins that a strict tool_choice downgrade
// lives in the Runtime: it is shared by clients of one runtime and invisible to
// a client attached to another runtime.
func TestRuntimeScopedToolChoiceIsolation(t *testing.T) {
	srvChoices, srv := newIsoChoiceServer(t)
	rt1 := corestate.New(corestate.Options{})
	rt2 := corestate.New(corestate.Options{})

	a := isoClient(t, srv.URL, rt1)
	isoComplete(t, a, "propose_plan") // named -> 400 -> downgraded retry with no field

	b := isoClient(t, srv.URL, rt2)
	isoComplete(t, b, "propose_plan") // must be named first: rt2 is not downgraded

	c := isoClient(t, srv.URL, rt1)
	isoComplete(t, c, "propose_plan") // rt1 already downgraded: retry with no field at once

	srvChoices.mu.Lock()
	choices := append([]string(nil), srvChoices.choices...)
	srvChoices.mu.Unlock()
	wantNamed := []bool{true, false, true, false, false}
	if len(choices) != len(wantNamed) {
		t.Fatalf("choices %v, want %d requests", choices, len(wantNamed))
	}
	for i, named := range wantNamed {
		if got := choices[i] != ""; got != named {
			t.Fatalf("request %d named=%v, want %v (all: %v)", i, got, named, choices)
		}
		if named && !strings.Contains(choices[i], "propose_plan") {
			t.Fatalf("request %d named something else: %q", i, choices[i])
		}
	}
}

// TestClientsWithoutRuntimeDoNotShareToolChoice pins the default: a client with
// no runtime keeps its own policy, so two clients never share a downgrade by
// accident.
func TestClientsWithoutRuntimeDoNotShareToolChoice(t *testing.T) {
	srvChoices, srv := newIsoChoiceServer(t)
	a := isoClient(t, srv.URL, nil)
	isoComplete(t, a, "propose_plan")
	b := isoClient(t, srv.URL, nil)
	isoComplete(t, b, "propose_plan")
	srvChoices.mu.Lock()
	choices := append([]string(nil), srvChoices.choices...)
	srvChoices.mu.Unlock()
	if len(choices) != 4 {
		t.Fatalf("choices %v", choices)
	}
	if choices[0] == "" || choices[2] == "" {
		t.Fatalf("the second client did not send its own named attempt: %v", choices)
	}
	if choices[1] != "" || choices[3] != "" {
		t.Fatalf("a retry kept a tool_choice: %v", choices)
	}
}

// isoReasoningServer rejects function tools unless reasoning_effort is the
// named value, and records the effort field of every request.
type isoReasoningServer struct {
	mu      sync.Mutex
	efforts []string
}

func newIsoReasoningServer(t *testing.T) (*isoReasoningServer, *httptest.Server) {
	t.Helper()
	s := &isoReasoningServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "gpt-6-luna", "max_model_len": 128000}}})
			return
		}
		var body struct {
			Tools           []json.RawMessage `json:"tools"`
			ReasoningEffort string            `json:"reasoning_effort"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		s.efforts = append(s.efforts, body.ReasoningEffort)
		s.mu.Unlock()
		if len(body.Tools) > 0 && body.ReasoningEffort != "none" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"Function tools with reasoning_effort are not supported. To use function tools, set reasoning_effort to 'none'."}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	t.Cleanup(srv.Close)
	return s, srv
}

// TestRuntimeScopedReasoningFallbackIsolation pins the reasoning_effort
// fallback to the Runtime as well.
func TestRuntimeScopedReasoningFallbackIsolation(t *testing.T) {
	rs, srv := newIsoReasoningServer(t)
	rt1 := corestate.New(corestate.Options{})
	rt2 := corestate.New(corestate.Options{})

	a := New(srv.URL+"/v1", "gpt-6-luna")
	a.PinContext(128000)
	a.SetRetry(0, time.Millisecond)
	a.SetRuntime(rt1)
	isoToolsComplete(t, a)

	b := New(srv.URL+"/v1", "gpt-6-luna")
	b.PinContext(128000)
	b.SetRetry(0, time.Millisecond)
	b.SetRuntime(rt2)
	isoToolsComplete(t, b)

	c := New(srv.URL+"/v1", "gpt-6-luna")
	c.PinContext(128000)
	c.SetRetry(0, time.Millisecond)
	c.SetRuntime(rt1)
	isoToolsComplete(t, c)

	rs.mu.Lock()
	efforts := append([]string(nil), rs.efforts...)
	rs.mu.Unlock()
	// a: retry (none), b: retry (none), c: shared fallback at once (none).
	want := []string{"", "none", "", "none", "none"}
	if len(efforts) != len(want) {
		t.Fatalf("efforts %v, want %v", efforts, want)
	}
	for i := range want {
		if efforts[i] != want[i] {
			t.Fatalf("effort %d = %q, want %q (all: %v)", i, efforts[i], want[i], efforts)
		}
	}
}

// isoToolsComplete sends one request with function tools and no reasoning
// effort; the strict server requires the runtime's fallback value.
func isoToolsComplete(t *testing.T, c *Client) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := c.Complete(ctx, []Message{{Role: RoleUser, Content: "go"}}, toolSpecForTest("propose_plan"), ChatOptions{}); err != nil {
		t.Fatalf("complete: %v", err)
	}
}

// isoRateServer returns 429 with Retry-After 1 for the first request it sees
// and 200 for the next one; the pattern repeats, so each client needs its own
// one-time wait budget.
type isoRateServer struct {
	mu    sync.Mutex
	n     int
	waits int
}

func newIsoRateServer(t *testing.T) (*isoRateServer, *httptest.Server) {
	t.Helper()
	s := &isoRateServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "m", "max_model_len": 8192}}})
			return
		}
		s.mu.Lock()
		s.n++
		first := s.n%2 == 1
		s.mu.Unlock()
		if first {
			w.Header().Set("Retry-After", "1")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"message":"rate limited"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":2,"completion_tokens":1}}`)
	}))
	t.Cleanup(srv.Close)
	return s, srv
}

// TestRuntimeScopedRateLimitIsolation pins the one-short-wait memory to the
// Runtime: each runtime gets its own wait, and a client on the already-waited
// runtime does not wait again.
func TestRuntimeScopedRateLimitIsolation(t *testing.T) {
	_, srv := newIsoRateServer(t)
	rt1 := corestate.New(corestate.Options{})
	rt2 := corestate.New(corestate.Options{})

	newRateClient := func(rt *corestate.Runtime) (*Client, *int) {
		c := New(srv.URL+"/v1", "m")
		c.PinContext(8192)
		c.SetRetry(1, time.Millisecond)
		if rt != nil {
			c.SetRuntime(rt)
		}
		waits := 0
		c.rateWait = func(time.Duration) { waits++ }
		return c, &waits
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	completeOnce := func(c *Client) error {
		_, _, err := c.Complete(ctx, []Message{{Role: RoleUser, Content: "go"}}, nil, ChatOptions{})
		return err
	}

	a, waitsA := newRateClient(rt1)
	if err := completeOnce(a); err != nil {
		t.Fatalf("runtime 1 first call: %v", err)
	}
	if *waitsA != 1 {
		t.Fatalf("runtime 1 waits %d, want 1", *waitsA)
	}

	b, waitsB := newRateClient(rt2)
	if err := completeOnce(b); err != nil {
		t.Fatalf("runtime 2 first call: %v", err)
	}
	if *waitsB != 1 {
		t.Fatalf("runtime 2 waits %d, want its own wait (1)", *waitsB)
	}

	// A client sharing runtime 1 already spent its one wait: a new 429 is not
	// waited again, so the call returns the error instead of retrying.
	c, waitsC := newRateClient(rt1)
	if err := completeOnce(c); err == nil {
		t.Fatal("the shared runtime must not wait twice")
	}
	if *waitsC != 0 {
		t.Fatalf("shared runtime waited again: %d", *waitsC)
	}
}
