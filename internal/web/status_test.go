package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// statusBody is the decoded GET /api/status response.
type statusBody struct {
	Models []statusRow `json:"models"`
}

// statusTestServer builds a server with the shipped token and asset FS so the
// tests run the real middleware chain.
func statusTestServer(t *testing.T, opts Options) *Server {
	t.Helper()
	if opts.Token == "" {
		opts.Token = "exchange-token"
	}
	if opts.Dist == nil {
		opts.Dist = distFS()
	}
	srv, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

// statusClient wraps the exchanged browser with a deadline, so a handler that
// blocks on a probe fails the test instead of hanging the package.
func statusClient(c *http.Client) *http.Client {
	return &http.Client{Jar: c.Jar, Timeout: 5 * time.Second}
}

// statusFetch reads GET /api/status; it is safe to call outside the test
// goroutine.
func statusFetch(c *http.Client, base string) (int, statusBody, []byte, error) {
	resp, err := c.Get(base + "/api/status")
	if err != nil {
		return 0, statusBody{}, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, statusBody{}, nil, err
	}
	var out statusBody
	if len(body) > 0 {
		if err := json.Unmarshal(body, &out); err != nil {
			return resp.StatusCode, statusBody{}, body, err
		}
	}
	return resp.StatusCode, out, body, nil
}

// mustStatus is statusFetch for the test goroutine: any failure is fatal.
func mustStatus(t *testing.T, c *http.Client, base string) (statusBody, []byte) {
	t.Helper()
	code, out, body, err := statusFetch(c, base)
	if err != nil {
		t.Fatalf("GET /api/status: %v (body %s)", err, body)
	}
	if code != http.StatusOK {
		t.Fatalf("GET /api/status: %d %s", code, body)
	}
	return out, body
}

// waitStatusWhere polls GET /api/status until ok accepts the rows. The window
// is short enough that the caller still exercises the background refresh.
func waitStatusWhere(t *testing.T, c *http.Client, base string, timeout time.Duration, ok func([]statusRow) bool) (statusBody, []byte) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last statusBody
	var raw []byte
	for {
		code, out, body, err := statusFetch(c, base)
		if err == nil && code == http.StatusOK {
			last, raw = out, body
			if ok(out.Models) {
				return out, raw
			}
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("status rows did not converge within %s: %+v (body %s)", timeout, last.Models, raw)
	return statusBody{}, nil
}

func TestStatusSecurityAndMethod(t *testing.T) {
	srv := statusTestServer(t, Options{Models: []Model{{Name: "main", Model: "m"}}})
	h := srv.Handler()
	c, base := exchange(t, h)

	resp := do(t, base, c, http.MethodGet, "/api/status", nil)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("content type %q", got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("cache control %q", got)
	}
	if got := resp.Header.Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'none'") {
		t.Fatalf("CSP %q", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("CORS header sent: %q", got)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("nosniff %q", got)
	}

	// A non-GET method with a valid cookie is a 405, not a 404 or a probe.
	resp = do(t, base, c, http.MethodPost, "/api/status", nil)
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST status %d: %s", resp.StatusCode, body)
	}
	var apiErr struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &apiErr); err != nil || apiErr.Error.Code != "bad_request" {
		t.Fatalf("POST error %s", body)
	}

	// The cookie is required like every other API path.
	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.Host = testHost
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no cookie: %d %s", rec.Code, rec.Body)
	}
	var unauthorized struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &unauthorized); err != nil || unauthorized.Error.Code != "unauthorized" {
		t.Fatalf("no cookie body %s", rec.Body)
	}

	// Host and Origin checks run before the handler.
	req = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.Host = "evil.example:8080"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("bad host: %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.Host = testHost
	req.Header.Set("Origin", "http://evil.example")
	req.AddCookie(&http.Cookie{Name: cookieName, Value: strings.Repeat("a", 64)})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("bad origin: %d", rec.Code)
	}
}

func TestStatusNeverBlocksOnSlowProbe(t *testing.T) {
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	// The endpoint keeps the probe waiting until the test has read status.
	var hits atomic.Int64
	ep := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"fake-1"}]}`)
	}))
	t.Cleanup(ep.Close)
	t.Cleanup(unblock) // LIFO: unblock the handler before closing the endpoint

	srv := statusTestServer(t, Options{
		Models: []Model{{Name: "main", Model: "fake-1"}},
		StatusProbe: func(ctx context.Context, name, model string) llm.ProbeResult {
			return llm.New(ep.URL, model).Probe(ctx)
		},
	})
	c, base := exchange(t, srv.Handler())
	client := statusClient(c)

	start := time.Now()
	first, raw := mustStatus(t, client, base)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("GET /api/status blocked %s while the endpoint was slow (body %s)", elapsed, raw)
	}
	if len(first.Models) != 1 || first.Models[0].Status != "checking" {
		t.Fatalf("first rows %+v", first.Models)
	}
	if _, err := time.Parse(time.RFC3339, first.Models[0].CheckedAt); err != nil {
		t.Fatalf("checked_at %q: %v", first.Models[0].CheckedAt, err)
	}
	// Exactly one background probe is waiting on the endpoint.
	deadline := time.Now().Add(2 * time.Second)
	for hits.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("endpoint probes = %d, want 1", got)
	}

	// The probe was not tied to the finished request: it completes and
	// updates the cache after the handler returned.
	unblock()
	waitStatusWhere(t, client, base, 5*time.Second, func(rows []statusRow) bool {
		return len(rows) == 1 && rows[0].Status == "online"
	})
	if got := hits.Load(); got != 1 {
		t.Fatalf("endpoint probes after the answer = %d, want 1", got)
	}
}

func TestStatusRefreshFindsOffline(t *testing.T) {
	ep := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"fake-1"}]}`)
	}))
	t.Cleanup(ep.Close)

	srv := statusTestServer(t, Options{
		Models: []Model{{Name: "main", Model: "fake-1"}},
		StatusProbe: func(ctx context.Context, name, model string) llm.ProbeResult {
			return llm.New(ep.URL, model).Probe(ctx)
		},
		statusRefresh: 200 * time.Millisecond,
	})
	c, base := exchange(t, srv.Handler())
	client := statusClient(c)
	waitStatusWhere(t, client, base, 5*time.Second, func(rows []statusRow) bool {
		return len(rows) == 1 && rows[0].Status == "online"
	})

	// The endpoint disappears. The cached row is still fresh, so the next
	// answer is the last known label, not an error and not "checking".
	ep.Close()
	cached, raw := mustStatus(t, client, base)
	if len(cached.Models) != 1 || cached.Models[0].Status != "online" {
		t.Fatalf("cached row after the endpoint closed: %+v (body %s)", cached.Models, raw)
	}

	// Outside the window a background probe notices the endpoint is gone.
	waitStatusWhere(t, client, base, 5*time.Second, func(rows []statusRow) bool {
		return len(rows) == 1 && rows[0].Status == "offline"
	})
}

func TestStatusOneProbePerModelWindow(t *testing.T) {
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	started := make(chan struct{}, 1)
	var probes atomic.Int64
	srv := statusTestServer(t, Options{
		Models: []Model{{Name: "main", Model: "m"}},
		StatusProbe: func(ctx context.Context, name, model string) llm.ProbeResult {
			probes.Add(1)
			select {
			case started <- struct{}{}:
			default:
			}
			<-release
			return llm.ProbeResult{Kind: llm.ProbeOK}
		},
	})
	c, base := exchange(t, srv.Handler())
	client := statusClient(c)

	// Hammer the endpoint while the first probe is held in flight.
	const hammers = 25
	errs := make(chan error, hammers)
	hammer := func() {
		go func() {
			code, _, body, err := statusFetch(client, base)
			if err == nil && code != http.StatusOK {
				err = fmt.Errorf("status %d: %s", code, body)
			}
			errs <- err
		}()
	}
	for i := 0; i < hammers; i++ {
		hammer()
	}
	for i := 0; i < hammers; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent GET /api/status: %v", err)
		}
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("the first GET did not start a probe")
	}
	if got := probes.Load(); got != 1 {
		t.Fatalf("probes while one is in flight = %d, want 1", got)
	}

	// A fresh cached row never starts another probe inside the window.
	unblock()
	waitStatusWhere(t, client, base, 5*time.Second, func(rows []statusRow) bool {
		return len(rows) == 1 && rows[0].Status == "online"
	})
	for i := 0; i < hammers; i++ {
		hammer()
	}
	for i := 0; i < hammers; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("cached GET /api/status: %v", err)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if got := probes.Load(); got != 1 {
		t.Fatalf("probes inside one window = %d, want 1", got)
	}
}

func TestStatusRowsShapeAndNoSecrets(t *testing.T) {
	var mu sync.Mutex
	probed := map[string]string{}
	probe := func(ctx context.Context, name, model string) llm.ProbeResult {
		mu.Lock()
		probed[name] = model
		mu.Unlock()
		switch name {
		case "main":
			return llm.ProbeResult{
				Kind:     llm.ProbeOK,
				Endpoint: "http://10.9.9.9:11434/v1",
				IDs:      []string{"served-secret"},
				Body:     []byte(`{"data":[{"id":"served-secret"}]}`),
			}
		case "fast":
			return llm.ProbeResult{
				Kind:     llm.ProbeAuthFailed,
				Status:   http.StatusUnauthorized,
				Endpoint: "http://10.9.9.9:11434/v1",
				Err:      errors.New("bad key sk-live-secret"),
			}
		}
		return llm.ProbeResult{}
	}
	srv := statusTestServer(t, Options{
		Models: []Model{
			{Name: "main", Model: "m-main"},
			{Name: "fast", Model: "m-fast", Remote: true},
		},
		StatusProbe: probe,
	})
	c, base := exchange(t, srv.Handler())
	client := statusClient(c)
	rows, raw := waitStatusWhere(t, client, base, 5*time.Second, func(rows []statusRow) bool {
		return len(rows) == 2 && rows[0].Status == "online" && rows[1].Status == "degraded"
	})

	if rows.Models[0].Name != "main" || rows.Models[0].Model != "m-main" || rows.Models[0].Remote {
		t.Fatalf("main row %+v", rows.Models[0])
	}
	if rows.Models[1].Name != "fast" || rows.Models[1].Model != "m-fast" || !rows.Models[1].Remote {
		t.Fatalf("fast row %+v", rows.Models[1])
	}
	for _, row := range rows.Models {
		if _, err := time.Parse(time.RFC3339, row.CheckedAt); err != nil {
			t.Fatalf("checked_at %q: %v", row.CheckedAt, err)
		}
	}

	// No endpoint URL, key, served id or probe error crosses the API.
	lower := strings.ToLower(string(raw))
	for _, leak := range []string{"10.9.9.9", "11434", "/v1", "http", "sk-live", "api_key", "endpoint", "served-secret"} {
		if strings.Contains(lower, leak) {
			t.Fatalf("status body leaks %q: %s", leak, raw)
		}
	}

	// Exact field names, no extras.
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("top-level json %s: %v", raw, err)
	}
	if len(top) != 1 || top["models"] == nil {
		t.Fatalf("top-level keys %v in %s", top, raw)
	}
	var rawRows []map[string]json.RawMessage
	if err := json.Unmarshal(top["models"], &rawRows); err != nil {
		t.Fatalf("models json %s: %v", raw, err)
	}
	wantKeys := []string{"checked_at", "model", "name", "remote", "status", "vision"}
	for i, row := range rawRows {
		keys := make([]string, 0, len(row))
		for k := range row {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if strings.Join(keys, ",") != strings.Join(wantKeys, ",") {
			t.Fatalf("row %d keys %v, want %v", i, keys, wantKeys)
		}
	}

	// Each configured model was probed once, with its name and id.
	mu.Lock()
	gotMain, gotFast, calls := probed["main"], probed["fast"], len(probed)
	mu.Unlock()
	if calls != 2 || gotMain != "m-main" || gotFast != "m-fast" {
		t.Fatalf("probe args %v, want main=m-main fast=m-fast", probed)
	}
}

func TestStatusEmptyModels(t *testing.T) {
	srv := statusTestServer(t, Options{})
	c, base := exchange(t, srv.Handler())
	code, out, raw, err := statusFetch(statusClient(c), base)
	if err != nil {
		t.Fatalf("GET /api/status: %v", err)
	}
	if code != http.StatusOK {
		t.Fatalf("empty status %d: %s", code, raw)
	}
	if out.Models == nil || len(out.Models) != 0 {
		t.Fatalf("empty models decoded to %+v", out.Models)
	}
	if got := strings.TrimSpace(string(raw)); got != `{"models":[]}` {
		t.Fatalf("empty body %q", got)
	}
}

func TestStatusNilProbeStaysChecking(t *testing.T) {
	srv := statusTestServer(t, Options{Models: []Model{{Name: "main", Model: "m"}}})
	c, base := exchange(t, srv.Handler())
	client := statusClient(c)
	for i := 0; i < 2; i++ {
		out, raw := mustStatus(t, client, base)
		if len(out.Models) != 1 || out.Models[0].Status != "checking" {
			t.Fatalf("nil probe rows %+v (body %s)", out.Models, raw)
		}
		if _, err := time.Parse(time.RFC3339, out.Models[0].CheckedAt); err != nil {
			t.Fatalf("checked_at %q: %v", out.Models[0].CheckedAt, err)
		}
	}
}

func TestStatusLabelMapping(t *testing.T) {
	cases := []struct {
		name string
		kind llm.ProbeKind
		want string
	}{
		{name: "ok", kind: llm.ProbeOK, want: "online"},
		{name: "slow", kind: llm.ProbeSlow, want: "degraded"},
		{name: "auth failed", kind: llm.ProbeAuthFailed, want: "degraded"},
		{name: "http error", kind: llm.ProbeHTTPError, want: "offline"},
		{name: "unreachable", kind: llm.ProbeUnreachable, want: "offline"},
		{name: "zero kind", kind: llm.ProbeKind(""), want: "offline"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := statusLabel(llm.ProbeResult{Kind: tc.kind}); got != tc.want {
				t.Fatalf("statusLabel(%q) = %q, want %q", tc.kind, got, tc.want)
			}
		})
	}
	// A slow success still answered, so the endpoint stays online; the
	// welcome adds its latency-based "slow" label on its own.
	if got := statusLabel(llm.ProbeResult{Kind: llm.ProbeOK, Latency: time.Hour}); got != "online" {
		t.Fatalf("slow ok = %q, want online", got)
	}
}

// The label "main" can mean another model after a change in Settings. What is
// known about the old one never shows for the new one, also not when its check
// answers late.
func TestStatusOfAnotherModelBehindALabel(t *testing.T) {
	late := make(chan struct{})
	src := newStatusSource(func(_ context.Context, _, model string) llm.ProbeResult {
		if model == "old" {
			<-late
			return llm.ProbeResult{Kind: llm.ProbeOK, IDs: []string{"old"}}
		}
		return llm.ProbeResult{Kind: llm.ProbeOK, IDs: []string{"qwen-file"}}
	}, 0)
	src.view(Model{Name: "main", Entry: "a", Model: "old", Remote: true})
	now := Model{Name: "main", Entry: "b"}
	if row := src.view(now); row.Status != "checking" || row.Entry != "b" || row.Remote {
		t.Fatalf("after the change: %+v", row)
	}
	close(late)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		row := src.view(now)
		if row.Served == "old" {
			t.Fatalf("the late answer of the old model shows: %+v", row)
		}
		if row.Status == "online" {
			if row.Served != "qwen-file" {
				t.Fatalf("row %+v", row)
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the new model was never checked")
}

// A no to a remote model is not an error of the session store.
func TestReasonOfASessionThatStaysHere(t *testing.T) {
	line := "konsolai: config: nothing was sent to api.example.test; this session ran on this machine. Choose a model on this machine to go on"
	if got := classifyTurnError(line); got != "nothing was sent to the remote model, as you chose" {
		t.Errorf("reason %q", got)
	}
	if got := turnReason(6, false, line); got != reasonStayedHere {
		t.Errorf("the refused turn says %q", got)
	}
	if got := turnReason(6, false, "konsolai: refused: this file can run code later"); got != "" {
		t.Errorf("a refused action has its own step, and says %q", got)
	}
}
