package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// TestClientSharedByConcurrentTurnsIsSafe reproduces the web concurrency
// contract's "shared llm clients are safe": two turns share one client and each
// turn installs its own pre-request policy and usage hook before calling. The
// client must not race on either the hooks or its internal fallback note when
// several turns use it at once.
func TestClientSharedByConcurrentTurnsIsSafe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "test", "max_model_len": 8192}}})
		case "/v1/chat/completions":
			_, _ = io.Copy(io.Discard, r.Body)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": "ok"}}},
				"usage":   map[string]int{"prompt_tokens": 3, "completion_tokens": 1},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	client := New(srv.URL+"/v1", "test")

	ctx := context.Background()
	var wg sync.WaitGroup
	for turn := 0; turn < 4; turn++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for call := 0; call < 10; call++ {
				// Every turn installs its own policy and usage hook, then calls;
				// this is what two concurrent web turns do on the shared client.
				client.SetPolicy(func() error { return nil })
				client.SetUsageHook(func(Usage) {})
				_, _, err := client.Complete(ctx, []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{})
				if err != nil {
					t.Errorf("complete: %v", err)
					return
				}
				// The failure note is read for the trace while another turn may
				// be recording its own fallback.
				_ = client.LastReasoningFallback()
			}
		}()
	}
	wg.Wait()
}
