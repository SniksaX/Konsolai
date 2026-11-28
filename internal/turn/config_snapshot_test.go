package turn

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
)

// TestTurnUsesOneImmutableConfigSnapshot reloads the service during the first
// turn: that turn keeps the old profile, while the next turn starts from the
// new snapshot.
func TestTurnUsesOneImmutableConfigSnapshot(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	write := func(mode string) {
		body := "defaults:\n  language:\n    mode: " + mode + "\n"
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("en")
	svc := configsvc.New(configsvc.Options{Path: path})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var bodies []string
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "test", "max_model_len": 8192}}})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(body))
		first := len(bodies) == 1
		mu.Unlock()
		if first {
			// Mutate the file and refresh the service while the turn is running.
			write("fr")
			if _, err := svc.Load(); err != nil {
				t.Errorf("reload: %v", err)
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		payload, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"delta": map[string]any{"content": "ok"}}}})
		_, _ = io.WriteString(w, "data: "+string(payload)+"\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	r := &Runner{
		Client:  llm.New(srv.URL+"/v1", "test"),
		Mem:     memory.NewGuard(nil, nil),
		Out:     io.Discard,
		Err:     io.Discard,
		Config:  svc,
		Version: "test",
		OpenConfirm: func(bool) (agent.Confirmer, func(), error) {
			return autoConfirm{}, func() {}, nil
		},
	}
	var firstOut, secondOut strings.Builder
	var errBuf strings.Builder
	r.Err = &errBuf
	r.Out = &firstOut
	req := Request{Text: "hello", Intent: "answer", Cwd: dir, New: true}
	if res := r.RunTurn(context.Background(), req); res.ExitCode != 0 {
		t.Fatalf("first turn exit %d err=%s", res.ExitCode, errBuf.String())
	}
	mu.Lock()
	firstBody := bodies[0]
	if len(bodies) > 1 {
		t.Fatalf("first turn made %d requests", len(bodies))
	}
	mu.Unlock()
	if !strings.Contains(firstBody, "Reply in English") {
		t.Fatalf("first turn did not keep English: %s", firstBody)
	}
	if got := r.Profile.Language.Mode; got != "en" {
		t.Fatalf("runner profile changed mid-turn: %q", got)
	}
	if got := svc.Snapshot().Language.Mode; got != "fr" {
		t.Fatalf("service snapshot %q", got)
	}

	r.Out = &secondOut
	if res := r.RunTurn(context.Background(), req); res.ExitCode != 0 {
		t.Fatalf("second turn exit %d", res.ExitCode)
	}
	mu.Lock()
	secondBody := bodies[len(bodies)-1]
	mu.Unlock()
	if !strings.Contains(secondBody, "Reply in French") {
		t.Fatalf("second turn did not use the new snapshot: %s", secondBody)
	}
	if got := r.Profile.Language.Mode; got != "fr" {
		t.Fatalf("runner profile after second turn: %q", got)
	}
}
