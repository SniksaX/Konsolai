package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

// TestStartupAppliesReasoningOptions runs the built binary with a main model
// that sets thinking_mode and reasoning_effort: the chat requests it sends
// must carry both.
func TestStartupAppliesReasoningOptions(t *testing.T) {
	bin := e2eKonsolai(t)
	inner := oneShotProvider(t)
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(r.URL.Path, "chat/completions") {
			mu.Lock()
			bodies = append(bodies, string(body))
			mu.Unlock()
		}
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		inner.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	xdg := t.TempDir()
	cfgPath := writeOneShotConfig(t, xdg, srv.URL+"/v1", "")
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	models := "  models:\n" +
		"    thinker:\n" +
		"      endpoint: " + srv.URL + "/v1\n" +
		"      model: test\n" +
		"      thinking_mode: enabled\n" +
		"      reasoning_effort: high\n" +
		"  roles:\n" +
		"    main: thinker\n" +
		"  agent:\n" +
		"    think_mode: \"on\"\n" // a call that must not think carries neither
	if err := os.WriteFile(cfgPath, append(cfg, models...), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errb := runBuiltBinary(t, bin, t.TempDir(), e2eChildEnv(t, xdg), nil,
		"--plain", "--config", cfgPath, "--intent", "answer", "say hello")
	if code != 0 {
		t.Fatalf("exit %d, want 0\nstdout: %s\nstderr: %s", code, out, errb)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) == 0 {
		t.Fatal("the model was never called")
	}
	for i, raw := range bodies {
		var body struct {
			Thinking struct {
				Type string `json:"type"`
			} `json:"thinking"`
			ReasoningEffort string `json:"reasoning_effort"`
		}
		if err := json.Unmarshal([]byte(raw), &body); err != nil {
			t.Fatal(err)
		}
		if body.Thinking.Type != "enabled" || body.ReasoningEffort != "high" {
			t.Errorf("request %d has thinking %q and reasoning_effort %q, want enabled and high", i+1, body.Thinking.Type, body.ReasoningEffort)
		}
	}
}
