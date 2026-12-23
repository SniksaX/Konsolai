package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestWebSetupGoesLiveWithoutRestart runs the built `konsolai web` with an
// empty config directory, saves a model through the setup route and gets an
// answer from that model in the same process.
func TestWebSetupGoesLiveWithoutRestart(t *testing.T) {
	bin := e2eKonsolai(t)
	provider := oneShotProvider(t)
	xdg, project := t.TempDir(), t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), scaledTestWait(60*time.Second))
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "web", "--no-open")
	cmd.Dir = project
	cmd.Env = e2eChildEnv(t, xdg)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		_ = cmd.Wait()
	})
	// The printed line carries the token: never put it in a failure message.
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal("the server printed no address")
	}
	page, err := url.Parse(strings.TrimSpace(line))
	if err != nil || page.Host == "" {
		t.Fatal("the server printed no valid address")
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	base := "http://" + page.Host
	call := func(method, target, body string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(body))
		if err != nil {
			t.Fatal("bad request")
		}
		req.Header.Set("Origin", base)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s failed", method)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}
	if code, _ := call(http.MethodGet, page.String(), ""); code != http.StatusOK {
		t.Fatalf("token exchange: %d", code)
	}
	if _, body := call(http.MethodGet, base+"/api/bootstrap", ""); !strings.Contains(body, `"setup_needed":true`) {
		t.Fatalf("bootstrap does not offer the setup: %s", body)
	}
	cfgPath := filepath.Join(xdg, "konsolai", "config.yaml")
	if _, err := os.Lstat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("a config file exists before Save: %v", err)
	}
	save := fmt.Sprintf(`{"setup":true,"name":"local","model":"test","endpoint":%q}`, provider.URL+"/v1")
	if code, body := call(http.MethodPost, base+"/api/config/models", save); code != http.StatusOK {
		t.Fatalf("save: %d %s", code, body)
	}
	if _, err := os.Lstat(cfgPath); err != nil {
		t.Fatal(err)
	}
	_, body := call(http.MethodGet, base+"/api/bootstrap", "")
	if strings.Contains(body, "setup_needed") || !strings.Contains(body, `"model":"test"`) {
		t.Fatalf("bootstrap after save: %s", body)
	}
	code, body := call(http.MethodPost, base+"/api/turns", `{"text":"say hello","intent":"answer","model":"main"}`)
	var turn struct {
		TurnID string `json:"turn_id"`
	}
	if json.Unmarshal([]byte(body), &turn) != nil || turn.TurnID == "" {
		t.Fatalf("turn: %d %s", code, body)
	}
	if _, stream := call(http.MethodGet, base+"/events?turn="+turn.TurnID, ""); !strings.Contains(stream, "built binary") {
		t.Fatalf("the saved model did not answer: %s", stream)
	}
}

func TestSetupModelTestStopsAtTheFirstOutput(t *testing.T) {
	event := func(w io.Writer, delta string) {
		fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":%s}]}\n\n", delta)
	}
	for _, tc := range []struct {
		name string
		h    http.HandlerFunc
		ok   bool
	}{
		{"answer", func(w http.ResponseWriter, r *http.Request) {
			event(w, `{"content":"OK"}`)
			w.(http.Flusher).Flush()
			<-r.Context().Done() // the caller must hang up, not wait
		}, true},
		{"reasoning", func(w http.ResponseWriter, r *http.Request) {
			event(w, `{"reasoning_content":"hm"}`)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}, true},
		{"empty", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "data: [DONE]\n\n") }, false},
		{"refused", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no chat", http.StatusBadRequest) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var chats atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
					fmt.Fprint(w, `{"data":[{"id":"m"}]}`)
					return
				}
				chats.Add(1)
				_, _ = io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "text/event-stream")
				tc.h(w, r)
			}))
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), scaledTestWait(20*time.Second))
			defer cancel()
			err := testSetupModel(ctx, config.Builtin(), config.Model{Endpoint: srv.URL + "/v1", Model: "m"})
			if (err == nil) != tc.ok {
				t.Fatalf("err=%v, want ok=%v", err, tc.ok)
			}
			if chats.Load() != 1 {
				t.Fatalf("%d chat requests, want 1", chats.Load())
			}
			var he *llm.HTTPError
			if tc.name == "refused" && !errors.As(err, &he) {
				t.Fatalf("err=%v, want the HTTP status", err)
			}
		})
	}
}
