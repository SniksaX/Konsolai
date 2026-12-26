package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

const testHost = "127.0.0.1:8080"

func testServer(t *testing.T) (*Server, *session.Memory) {
	t.Helper()
	mem := session.NewMemory(session.MemoryOptions{})
	if _, err := mem.CreateSession(context.Background(), storeSession()); err != nil {
		t.Fatal(err)
	}
	srv, err := New(Options{Sessions: mem, CWD: "/tmp/project", Profile: "p", History: "not-saved", Approval: "ask", Port: 0, Token: "exchange-token", Dist: distFS(),
		StartTurn: func(context.Context, TurnRequest, event.Sink, interaction.Interactor) turn.Result {
			return turn.Result{}
		}})
	if err != nil {
		t.Fatal(err)
	}
	return srv, mem
}

func storeSession() store.NewSession {
	return store.NewSession{Profile: "p", Title: "demo", CWD: "/tmp/project", Mode: "answer"}
}

// originTransport sends what the page sends: its key with every request, and the
// loopback Origin with one that changes something. An empty origin is not added.
type originTransport struct {
	base   http.RoundTripper
	origin string
	key    string
}

func (t originTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if t.key != "" && r.Header.Get(keyHeader) == "" {
		r = r.Clone(r.Context())
		r.Header.Set(keyHeader, t.key)
	}
	if t.origin != "" && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("Origin") == "" {
		r = r.Clone(r.Context())
		r.Header.Set("Origin", t.origin)
	}
	return t.base.RoundTrip(r)
}

// signedIn is a browser that used the link with token.
func signedIn(t *testing.T, base, token string) *http.Client {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+keyPath, strings.NewReader(`{"token":"`+token+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", base)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || resp.StatusCode != http.StatusOK || body.Key == "" || len(resp.Cookies()) != 0 {
		t.Fatalf("sign in: %d, %v, cookies %v", resp.StatusCode, err, resp.Cookies())
	}
	return &http.Client{
		Transport:     originTransport{base: http.DefaultTransport, origin: base, key: body.Key},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// exchange signs in with the first link of a test server.
func exchange(t *testing.T, h http.Handler) (*http.Client, string) {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return signedIn(t, ts.URL, "exchange-token"), ts.URL
}

func do(t *testing.T, base string, c *http.Client, method, target string, body io.Reader) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, base+target, body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestTokenExchangeAndHeaders(t *testing.T) {
	srv, _ := testServer(t)
	h := srv.Handler()
	// No key, and a token in the address instead of one.
	for _, target := range []string{"/api/bootstrap?token=" + srv.Token(), "/api/bootstrap"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Host = testHost
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: %d", target, rec.Code)
		}
	}
	c, base := exchange(t, h)
	resp := do(t, base, c, http.MethodGet, "/api/bootstrap", nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bootstrap %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'none'") {
		t.Fatal("missing CSP")
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("Referrer-Policy") != "no-referrer" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("missing security headers")
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("CORS header sent")
	}
}

func TestHostOriginAndTraversal(t *testing.T) {
	srv, _ := testServer(t)
	h := srv.Handler()
	c, base := exchange(t, h)
	for _, host := range []string{"evil.example:8080"} {
		req := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("host %s: %d", host, rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
	req.Host = testHost
	req.Header.Set("Origin", "http://evil.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("origin %d", rec.Code)
	}
	for _, target := range []string{"/assets/../index.html", "/assets/%2e%2e/index.html"} {
		resp := do(t, base, c, http.MethodGet, target, nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: %d", target, resp.StatusCode)
		}
	}
}

func TestBootstrapAndSessions(t *testing.T) {
	srv, mem := testServer(t)
	h := srv.Handler()
	c, base := exchange(t, h)
	resp := do(t, base, c, http.MethodGet, "/api/bootstrap", nil)
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), `"history":"not-saved"`) || !strings.Contains(string(b), `"cwd":"/tmp/project"`) {
		t.Fatalf("bootstrap %s", b)
	}
	resp = do(t, base, c, http.MethodGet, "/api/sessions", nil)
	b, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), `"title":"demo"`) || !strings.Contains(string(b), `"projects"`) {
		t.Fatalf("sessions %s", b)
	}
	ctx := context.Background()
	id, _ := mem.CreateSession(ctx, storeSession())
	seq, _ := mem.NextSeq(ctx, id)
	_ = mem.AppendMessage(ctx, id, seq, store.Message{Role: "user", Content: `<script>alert(1)</script> [x](javascript:alert(1))`})
	resp = do(t, base, c, http.MethodGet, "/api/sessions/"+id, nil)
	b, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("session %d %s", resp.StatusCode, b)
	}
	var decoded struct {
		Messages []struct {
			HTML string `json:"html"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Messages) == 0 || strings.Contains(decoded.Messages[0].HTML, "<script") || strings.Contains(strings.ToLower(decoded.Messages[0].HTML), "javascript:") {
		t.Fatalf("unsafe HTML: %s", b)
	}
	if !strings.Contains(string(b), `"html"`) || !strings.Contains(string(b), `"file_changes"`) {
		t.Fatalf("session shape: %s", b)
	}
}

func TestBodyCap(t *testing.T) {
	srv, _ := testServer(t)
	c, base := exchange(t, srv.Handler())
	big := strings.NewReader(strings.Repeat("x", maxBodyBytes+1))
	resp := do(t, base, c, http.MethodPost, "/api/turns", big)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("body cap %d", resp.StatusCode)
	}
}
