package scout

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestScoutRateLimitNoticeGoesThroughTheSink: a scout's 429 wait is announced
// as a notice frame naming the scout, never on the parent's raw stderr line
// (the inherited notice), for a terminal and for a live page alike.
func TestScoutRateLimitNoticeGoesThroughTheSink(t *testing.T) {
	p := newProject(t)
	_, url := newFakeModel(t, func(turnOf) llm.Message { return finish("main is in main.go") })
	var hits atomic.Int32
	// One 429 in front of the fake model.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/chat/completions") && hits.Add(1) == 1 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		target := strings.TrimSuffix(url, "/v1") + r.URL.Path
		req, _ := http.NewRequestWithContext(r.Context(), r.Method, target, r.Body)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		buf := make([]byte, 32<<10)
		for {
			n, rerr := resp.Body.Read(buf)
			_, _ = w.Write(buf[:n])
			if rerr != nil {
				break
			}
		}
	}))
	t.Cleanup(srv.Close)
	for _, live := range []bool{false, true} {
		hits.Store(0)
		cfg := baseConfig(p, srv.URL+"/v1")
		var parentLine atomic.Int32
		cfg.Client.SetRateLimitHandlers(func(time.Duration) {}, func(int) { parentLine.Add(1) })
		sink := &liveSink{live: live}
		cfg.Sink = sink
		res := Run(context.Background(), cfg)
		if res.Status != event.AgentDone {
			t.Fatalf("live=%v: status %s (%s)", live, res.Status, res.Err)
		}
		if parentLine.Load() != 0 {
			t.Fatalf("live=%v: the scout's 429 used the parent's stderr notice", live)
		}
		found := false
		for _, e := range sink.Events() {
			if n, ok := e.(event.Notice); ok && n.Text == "a1: rate limited, retrying in 2s" && n.Level == event.LevelMuted {
				found = true
			}
		}
		if !found {
			t.Fatalf("live=%v: no notice frame in %+v", live, sink.Events())
		}
	}
}
