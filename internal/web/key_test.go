package web

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/trace"
)

// TestFabricatedKeyIsRejected: a local process cannot make up a key.
func TestFabricatedKeyIsRejected(t *testing.T) {
	srv, _ := testServer(t)
	h := srv.Handler()
	req := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
	req.Host = testHost
	req.Header.Set(keyHeader, strings.Repeat("a", 64))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("fabricated key accepted: %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("fabricated key error is not JSON: %q", rec.Header().Get("Content-Type"))
	}
}

// TestEachLinkGivesAWorkingKey checks that the key of the first link still works
// after the second one was used.
func TestEachLinkGivesAWorkingKey(t *testing.T) {
	srv, _ := testServer(t)
	first, base := exchange(t, srv.Handler())
	second := signedIn(t, base, srv.Token())
	for i, c := range []*http.Client{first, second} {
		resp := do(t, base, c, http.MethodGet, "/api/bootstrap", nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("key %d: status %d", i, resp.StatusCode)
		}
	}
}

// TestServeGivesANewLinkAfterEachUse runs the real entry point: the printed link
// has its token behind "#", and using it prints the next one.
func TestServeGivesANewLinkAfterEachUse(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	lines, done := make(chan string, 4), make(chan error, 1)
	go func() {
		_, err := Serve(ctx, RunOptions{NoOpen: true, Options: Options{CWD: t.TempDir(), Version: "test"}}, func(line string) { lines <- line })
		done <- err
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	next := func() *url.URL {
		t.Helper()
		select {
		case line := <-lines:
			u, err := url.Parse(line[strings.LastIndex(line, "http://"):])
			if err != nil || u.RawQuery != "" || !strings.HasPrefix(u.Fragment, "token=") {
				t.Fatal("not a link with a token behind #")
			}
			return u
		case <-time.After(10 * time.Second):
			t.Fatal("no link was printed")
			return nil
		}
	}
	first := next()
	token := strings.TrimPrefix(first.Fragment, "token=")
	signedIn(t, "http://"+first.Host, token)
	second := next()
	if second.Host != first.Host || second.Fragment == first.Fragment {
		t.Fatal("the new link is not new")
	}
	signedIn(t, "http://"+first.Host, strings.TrimPrefix(second.Fragment, "token="))
}

// TestTraceHasNoKey: the log names the path of a request and nothing else of it.
func TestTraceHasNoKey(t *testing.T) {
	var out bytes.Buffer
	logger, err := trace.Open(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() { trace.Install(nil) })
	srv, _ := testServer(t)
	token := srv.Token()
	c, base := exchange(t, srv.Handler())
	key := c.Transport.(originTransport).key
	resp := do(t, base, c, http.MethodGet, "/api/sessions?q="+key, nil)
	resp.Body.Close()
	resp = do(t, base, &http.Client{}, http.MethodGet, "/?token="+token, nil)
	resp.Body.Close()
	trace.Install(nil)
	logger.Close()
	raw, err := os.ReadFile(logger.Path())
	if err != nil {
		t.Fatal(err)
	}
	log := string(raw) + out.String()
	if !strings.Contains(log, "/api/key") || !strings.Contains(log, "/api/sessions") {
		t.Fatalf("the trace misses the requests")
	}
	for _, secret := range []string{key, token, srv.Token()} {
		if strings.Contains(log, secret) {
			t.Fatal("the trace has a key or a token")
		}
	}
}
