package scout

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// TestLeadAndFourAgentsShareTheEndpointLimit: the lead and four agents make
// model and tool calls at the same time against one fake endpoint whose
// limiter is 3 (run with -race). At most 3 requests are ever in flight, at
// least one call waited for a slot, and every agent finishes.
func TestLeadAndFourAgentsShareTheEndpointLimit(t *testing.T) {
	p := newProject(t)
	var inFlight, peak, requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"test","max_model_len":32768}]}`))
			return
		}
		n := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			old := peak.Load()
			if n <= old || peak.CompareAndSwap(old, n) {
				break
			}
		}
		requests.Add(1)
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []llm.Message `json:"messages"`
		}
		_ = json.Unmarshal(raw, &req)
		tools := 0
		for _, m := range req.Messages {
			if m.Role == llm.RoleTool {
				tools++
			}
		}
		time.Sleep(15 * time.Millisecond)
		msg := toolCalls(call("r"+strconv.Itoa(tools), "read_file", map[string]string{"path": "main.go"}))
		if tools >= 2 {
			msg = finish("read main.go twice")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": msg}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5},
		})
	}))
	t.Cleanup(srv.Close)

	rt := corestate.New(corestate.Options{})
	lead := llm.New(srv.URL+"/v1", "test")
	lead.PinContext(32768)
	lead.SetRetry(0, time.Millisecond)
	lead.SetRuntime(rt)
	lead.SetConcurrency(3)
	t.Setenv("NO_COLOR", "1")
	var out, errw bytes.Buffer
	sink := ui.NewEventSink(ui.EventSinkOptions{Out: &out, Err: &errw, Transcript: true, Width: func() int { return 80 }})

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	wg.Add(1)
	go func() {
		defer wg.Done()
		reg := tools.NewRegistry(p.guard, io.Discard, nil, nil, nil)
		err := agent.Run(context.Background(), agent.Config{
			Client: lead, Tools: reg, Confirmer: &Confirmer{}, Out: io.Discard, Err: io.Discard,
			Sink: sink, Guard: p.guard, MaxSteps: 6, Intent: "act", HideStats: true, Plain: true,
		}, "", "read main.go")
		if err != nil {
			errs <- err
		}
	}()
	results := make([]Result, 4)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cfg := baseConfig(p, srv.URL+"/v1")
			cfg.ID, cfg.Task, cfg.Sink = "a"+strconv.Itoa(i+1), "read main.go", sink
			cfg.Client = lead.Child()
			results[i] = Run(context.Background(), cfg)
		}(i)
	}
	// The lead approves plan files while the agents check paths.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			p.guard.AllowPlanFiles([]string{"out" + strconv.Itoa(i) + ".txt"})
			time.Sleep(time.Millisecond)
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("lead: %v", err)
	}
	for _, r := range results {
		if r.Status != event.AgentDone {
			t.Fatalf("%s: status %s (%s)", r.ID, r.Status, r.Err)
		}
	}
	if peak.Load() != 3 {
		t.Fatalf("peak in-flight requests %d, want exactly the limit 3", peak.Load())
	}
	if requests.Load() != 15 {
		t.Fatalf("%d model requests, want 15 (3 per agent)", requests.Load())
	}
}
