package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/turn"
)

type recorder struct {
	mu     sync.Mutex
	events []event.Event
}

func (r *recorder) Emit(e event.Event) {
	r.mu.Lock()
	r.events = append(r.events, e)
	r.mu.Unlock()
}

func (r *recorder) WantsPlanEvents() bool { return true }

type refuseConfirmer struct{}

func (refuseConfirmer) Confirm(string, string) (interaction.Decision, string, error) {
	return interaction.Reject, "", nil
}

func (refuseConfirmer) ConfirmForced(string, string) (interaction.Decision, string, error) {
	return interaction.Reject, "", nil
}

var _ agent.Confirmer = refuseConfirmer{}

type fakeProvider struct {
	mu    sync.Mutex
	first bool
}

func (p *fakeProvider) client(t *testing.T) *llm.Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "test", "max_model_len": 16384}}})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "Classify the user's request") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": "answer"}}},
				"usage":   map[string]int{"prompt_tokens": 5, "completion_tokens": 2},
			})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		payload, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"delta": map[string]any{"content": "hello from the fake"}}}})
		_, _ = io.WriteString(w, "data: "+string(payload)+"\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return llm.New(srv.URL+"/v1", "test")
}

func TestStartTurnEmitsOrderedAnswerEvents(t *testing.T) {
	provider := &fakeProvider{}
	client := provider.client(t)
	profile := config.Builtin()
	profile.Name = "default"
	var errBuf bytes.Buffer
	start := func(ctx context.Context, req TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
		r := &turn.Runner{
			Profile: profile, Client: client,
			Mem: memory.NewGuard(nil, nil), Out: io.Discard, Err: &errBuf,
			Version: "test", Sink: sink,
			OpenConfirm: func(bool) (agent.Confirmer, func(), error) { return refuseConfirmer{}, func() {}, nil },
		}
		cwd := t.TempDir()
		return r.RunTurn(ctx, turn.Request{Text: req.Text, Intent: req.Intent, Cwd: cwd, Plain: true})
	}
	rec := &recorder{}
	res := start(context.Background(), TurnRequest{Text: "say hello"}, rec, nil)
	if res.ExitCode != 0 {
		t.Fatalf("exit %d answer %q err %q", res.ExitCode, res.Answer, errBuf.String())
	}
	rec.mu.Lock()
	events := append([]event.Event(nil), rec.events...)
	rec.mu.Unlock()
	if len(events) == 0 || event.Type(events[0]) != "turn_started" {
		t.Fatalf("first event %v", events)
	}
	last := events[len(events)-1]
	if event.Type(last) != "turn_ended" {
		t.Fatalf("last event %v", last)
	}
	n := 0
	for _, e := range events {
		if event.Type(e) == "turn_ended" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("turn_ended count %d", n)
	}
}
