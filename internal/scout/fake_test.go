package scout

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
)

// turnOf is what the fake model sees of one scout request: the task (the
// first user message) and the tool results so far.
type turnOf struct {
	Task  string
	Tools []llm.Message
	Body  string
}

// fakeModel serves /v1/models and answers each chat request with the message
// script returns for it. Usage is fixed per call so budgets are exact.
type fakeModel struct {
	mu     sync.Mutex
	calls  int
	bodies []string
	script func(turnOf) llm.Message
	block  func(turnOf) bool
	usage  [2]int
}

func newFakeModel(t *testing.T, script func(turnOf) llm.Message) (*fakeModel, string) {
	t.Helper()
	f := &fakeModel{script: script, usage: [2]int{100, 20}}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "test", "max_model_len": 32768}}})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []llm.Message `json:"messages"`
		}
		_ = json.Unmarshal(raw, &req)
		in := turnOf{Body: string(raw)}
		for _, m := range req.Messages {
			if m.Role == llm.RoleUser && in.Task == "" {
				in.Task = m.Content
			}
			if m.Role == llm.RoleTool {
				in.Tools = append(in.Tools, m)
			}
		}
		f.mu.Lock()
		f.calls++
		f.bodies = append(f.bodies, string(raw))
		block := f.block
		usage := f.usage
		f.mu.Unlock()
		if block != nil && block(in) {
			<-r.Context().Done()
			return
		}
		msg := f.script(in)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": msg}},
			"usage":   map[string]int{"prompt_tokens": usage[0], "completion_tokens": usage[1]},
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return f, srv.URL + "/v1"
}

func (f *fakeModel) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func call(id, name string, args any) llm.ToolCall {
	raw, _ := json.Marshal(args)
	c := llm.ToolCall{ID: id, Type: "function"}
	c.Function.Name = name
	c.Function.Arguments = string(raw)
	return c
}

func toolCalls(calls ...llm.ToolCall) llm.Message {
	return llm.Message{Role: llm.RoleAssistant, ToolCalls: calls}
}

func finish(summary string) llm.Message {
	return toolCalls(call("fin", "finish", map[string]string{"summary": summary}))
}

// project is a temp project root with a source file, the active config (with
// a database password) inside it, and the secrets file under HOME.
type project struct {
	root    string
	secrets string
	guard   *safety.Guard
}

func newProject(t *testing.T) project {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(root, "config.yaml")
	body := "defaults:\n  database:\n    url: postgres://u:hunter2@db.internal.example:5432/k\n"
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	secrets := filepath.Join(home, ".config", "konsolai", "secrets")
	if err := os.MkdirAll(filepath.Dir(secrets), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secrets, []byte("main=sk-secretvalue000000000000000000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("KONSOLAI_CONFIG", cfg)
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	return project{root: root, secrets: secrets, guard: g}
}

func baseConfig(p project, url string) Config {
	c := llm.New(url, "test")
	c.PinContext(32768)
	c.SetRetry(0, time.Millisecond)
	return Config{ID: "a1", Task: "find main", Model: "test", Client: c, Guard: p.guard, Budget: 20000}
}

// liveSink records frames and opts into the live stream like the web page.
type liveSink struct {
	mu     sync.Mutex
	events []event.Event
	live   bool
}

func (s *liveSink) Emit(e event.Event) {
	s.mu.Lock()
	s.events = append(s.events, e)
	s.mu.Unlock()
}

func (s *liveSink) WantsLiveEvents() bool { return s.live }

func (s *liveSink) Events() []event.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]event.Event(nil), s.events...)
}

func toolText(in turnOf) string {
	var b strings.Builder
	for _, m := range in.Tools {
		b.WriteString(m.Content)
		b.WriteString("\n")
	}
	return b.String()
}

func transcriptText(r Result) string {
	var b strings.Builder
	for _, m := range r.Transcript {
		b.WriteString(m.Content)
		b.WriteString("\n")
	}
	return b.String()
}
