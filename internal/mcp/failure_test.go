package mcp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// flaky is an MCP server over HTTP that can stop answering.
type flaky struct {
	url  string
	hits atomic.Int32
	mode atomic.Int32 // 0 answers, 1 hangs up, 2 says nothing
}

func newFlaky(t *testing.T) *flaky {
	t.Helper()
	f := &flaky{}
	srv := newFakeServer("basic")
	real := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil)
	end := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		switch f.mode.Load() {
		case 1:
			// As when nobody listens there any more.
			if conn, _, err := http.NewResponseController(w).Hijack(); err == nil {
				_ = conn.Close()
			}
		case 2:
			// The client takes leave with another request, which may end at once.
			if body, _ := io.ReadAll(r.Body); !bytes.Contains(body, []byte("server/discover")) && !bytes.Contains(body, []byte("initialize")) {
				return
			}
			select {
			case <-r.Context().Done():
			case <-end:
			}
		default:
			real.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(func() { close(end); ts.CloseClientConnections(); ts.Close() })
	f.url = ts.URL
	return f
}

// clock is a time that only the test moves.
type clock struct{ at atomic.Int64 }

func (c *clock) now() time.Time       { return time.Unix(1_800_000_000, c.at.Load()) }
func (c *clock) wait(d time.Duration) { c.at.Add(int64(d)) }
func managerAt(t *testing.T, url string) (*Manager, *clock) {
	t.Helper()
	m, err := NewManager([]Spec{{Name: "notes", Transport: "http", URL: url, Enabled: true, Timeout: 20 * time.Second}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{}
	m.now = c.now
	t.Cleanup(func() { _ = m.CloseAll() })
	return m, c
}

func TestAServerWithoutAnswerIsLeftAlone(t *testing.T) {
	f := newFlaky(t)
	f.mode.Store(1)
	m, clock := managerAt(t, f.url)
	ctx := context.Background()
	if _, err := m.Tools(ctx, "notes"); err == nil || strings.Contains(err.Error(), "next try") {
		t.Fatalf("the first try: %v", err)
	}
	tried := f.hits.Load()
	if left, failing := m.Failing("notes"); tried == 0 || !failing || left != retryAfter || m.Known("notes") != "down" || m.ServerDown("notes") {
		t.Fatalf("%d requests, %s, %v, %s", tried, left, failing, m.Known("notes"))
	}
	clock.wait(retryAfter - time.Second)
	for range 3 {
		if _, err := m.Tools(ctx, "notes"); err == nil || !strings.Contains(err.Error(), `mcp: server "notes": no answer, the next try is in 1s`) {
			t.Fatalf("a later message: %v", err)
		}
	}
	if _, err := m.Call(ctx, "notes", "echo", nil); err == nil || f.hits.Load() != tried {
		t.Fatalf("%v, %d more requests", err, f.hits.Load()-tried)
	}

	// After the time it is tried again, once.
	clock.wait(2 * time.Second)
	if _, err := m.Tools(ctx, "notes"); err == nil || f.hits.Load() == tried {
		t.Fatalf("not tried again after %s: %v", retryAfter, err)
	}
	tried = f.hits.Load()
	if _, err := m.Tools(ctx, "notes"); err == nil || f.hits.Load() != tried {
		t.Fatal("tried twice")
	}

	// The user asks, and the server is back.
	f.mode.Store(0)
	m.Retry("notes")
	if tools, err := m.Tools(ctx, "notes"); err != nil || len(tools) == 0 || m.Known("notes") != "connected" {
		t.Fatalf("%v, %s", err, m.Known("notes"))
	}
	m.Retry("nobody")
}

func TestAServerThatSaysNothing(t *testing.T) {
	f := newFlaky(t)
	f.mode.Store(2)
	m, clock := managerAt(t, f.url)
	give := func(after time.Duration) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		before := f.hits.Load()
		go func() { _, err := m.Tools(ctx, "notes"); done <- err }()
		for f.hits.Load() == before {
			time.Sleep(time.Millisecond)
		}
		clock.wait(after)
		cancel()
		if err := <-done; err == nil {
			t.Fatal("no error")
		}
	}
	// A quick stop by the user says nothing about the server.
	give(time.Second)
	if _, failing := m.Failing("notes"); failing {
		t.Fatal("a stop after a second counts against the server")
	}
	// The turn ended after a long wait in vain.
	give(slowAnswer)
	if _, failing := m.Failing("notes"); !failing {
		t.Fatal("the next message waits again")
	}
}

// A server that crashed again after its restart comes back without a new start
// of Konsolai, and may crash and restart once again.
func TestADownServerIsTriedAgain(t *testing.T) {
	m, err := NewManager([]Spec{stdioSpec(t, "basic", nil)}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	clock := &clock{}
	m.now = clock.now
	t.Cleanup(func() { _ = m.CloseAll() })
	ctx := context.Background()
	for name, again := range map[string]func(){"after a while": func() { clock.wait(retryAfter) }, "when asked": func() { m.Retry("fake") }} {
		if _, err := m.Call(ctx, "fake", "crash-always", nil); !errors.Is(err, ErrServerDown) || !m.ServerDown("fake") {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := m.Call(ctx, "fake", "echo", nil); !errors.Is(err, ErrServerDown) {
			t.Fatalf("%s: tried at once: %v", name, err)
		}
		again()
		if _, err := m.Call(ctx, "fake", "echo", nil); err != nil || m.ServerDown("fake") || serverRestarted(t, m, "fake") {
			t.Fatalf("%s: %v", name, err)
		}
	}
}
