package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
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
	provider := oneShotProvider(t)
	xdg, project := t.TempDir(), t.TempDir()
	web := startBuiltWeb(t, xdg, project)
	if _, body := web.call(http.MethodGet, "/api/bootstrap", ""); !strings.Contains(body, `"setup_needed":true`) {
		t.Fatalf("bootstrap does not offer the setup: %s", body)
	}
	cfgPath := filepath.Join(xdg, "konsolai", "config.yaml")
	if _, err := os.Lstat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("a config file exists before Save: %v", err)
	}
	web.saveModel(provider.URL + "/v1")
	if _, err := os.Lstat(cfgPath); err != nil {
		t.Fatal(err)
	}
	_, body := web.call(http.MethodGet, "/api/bootstrap", "")
	if strings.Contains(body, "setup_needed") || !strings.Contains(body, `"model":"test"`) {
		t.Fatalf("bootstrap after save: %s", body)
	}
	id, _ := web.startTurn("", "answer", "say hello")
	if stream := web.finish(id); !strings.Contains(stream, "built binary") {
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
