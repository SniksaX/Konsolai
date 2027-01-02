package llm

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// The network changes: the first connection stays open and nothing passes any more. The
// next call gets a new connection long before the silence counts as a slow model.
func TestDeadConnectionIsLeft(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)

	var dead atomic.Bool
	var conns atomic.Int32
	front, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = front.Close() })
	go func() {
		for {
			in, err := front.Accept()
			if err != nil {
				return
			}
			first := conns.Add(1) == 1
			out, err := net.Dial("tcp", srv.Listener.Addr().String())
			if err != nil {
				_ = in.Close()
				continue
			}
			pass := func(to, from net.Conn) {
				buf := make([]byte, 32<<10)
				for {
					n, err := from.Read(buf)
					if err != nil {
						_ = to.Close()
						return
					}
					if first && dead.Load() {
						continue
					}
					_, _ = to.Write(buf[:n])
				}
			}
			go pass(out, in)
			go pass(in, out)
		}
	}()

	c := New("https://"+front.Addr().String()+"/v1", "main-model")
	c.retryWait = time.Millisecond
	c.dial = func(context.Context) bool { return true } // a look would count as a connection
	tr := c.http.Transport.(*http.Transport)
	if tr.HTTP2 == nil || tr.HTTP2.SendPingTimeout != pingAfter || tr.HTTP2.PingTimeout != pingWait {
		t.Fatalf("no check of the connection: %+v", tr.HTTP2)
	}
	tr.HTTP2.SendPingTimeout, tr.HTTP2.PingTimeout = 100*time.Millisecond, 100*time.Millisecond
	tr.TLSClientConfig = &tls.Config{RootCAs: srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs, ServerName: "example.com"}
	ask := func() {
		t.Helper()
		if _, _, err := c.Complete(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, ChatOptions{IdleTimeout: 20 * time.Second}); err != nil {
			t.Fatal(err)
		}
	}
	ask()
	dead.Store(true)
	began := time.Now()
	ask()
	if took := time.Since(began); took > 10*time.Second || conns.Load() != 2 {
		t.Fatalf("answered after %v over %d connections", took, conns.Load())
	}
}

// gone is a server that answers, and a connection that breaks and comes back after looks.
func gone(t *testing.T, looks int32, broken *atomic.Bool) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if broken.Load() {
			if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
				_ = conn.Close()
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	c.retryWait, c.offlineEvery = time.Millisecond, time.Millisecond
	var n atomic.Int32
	c.dial = func(context.Context) bool {
		if n.Add(1) > looks {
			broken.Store(false)
			return true
		}
		return false
	}
	return c
}

func TestWaitsForTheConnection(t *testing.T) {
	ask := func(ctx context.Context, c *Client) ([]Retry, error) {
		var told []Retry
		_, _, err := c.Complete(ctx, []Message{{Role: "user", Content: "hi"}}, nil, ChatOptions{OnRetry: func(r Retry) { told = append(told, r) }})
		return told, err
	}
	var broken atomic.Bool
	c := gone(t, 5, &broken)
	if _, err := ask(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	broken.Store(true)
	told, err := ask(t.Context(), c)
	if err != nil || len(told) != 1 || !told[0].Offline || told[0].Wait != offlineWait {
		t.Fatalf("%v, told %+v: want one wait", err, told)
	}

	// A Stop ends the wait at once.
	c = gone(t, 1<<30, &broken)
	broken.Store(false)
	if _, err := ask(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	broken.Store(true)
	ctx, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer stop()
	if _, err := ask(ctx, c); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("after a stop: %v", err)
	}

	// An address that never answered fails as before.
	c = gone(t, 1<<30, &broken)
	told, err = ask(t.Context(), c)
	if err == nil || len(told) != c.retries || slices.ContainsFunc(told, func(r Retry) bool { return r.Offline }) {
		t.Fatalf("%v, told %+v", err, told)
	}

	// The wait has an end.
	o := offline{left: 5 * time.Millisecond}
	c.answeredBefore().Store(true)
	if again, err := c.waitOnline(t.Context(), &o, &DroppedError{Err: io.EOF}, nil); again || err != nil || o.left > 0 {
		t.Fatalf("again %v, %v, left %v", again, err, o.left)
	}
}
