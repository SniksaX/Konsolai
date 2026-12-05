package turn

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

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// v071Provider is one fake OpenAI-compatible endpoint that records every chat
// request. The router call gets a JSON decision, every other call one short
// streamed answer. brokenTools makes it answer like the local llama.cpp server
// in the 0.7.1 evidence: HTTP 500 "Failed to parse tool call arguments as
// JSON" for any request (router included) once chatFails is set.
type v071Provider struct {
	srv       *httptest.Server
	mu        sync.Mutex
	systems   []string
	chatFails bool
}

func newV071Provider(t *testing.T, chatFails bool) *v071Provider {
	t.Helper()
	p := &v071Provider{chatFails: chatFails}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "m", "max_model_len": 8192}}})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(raw, &body)
		system := ""
		if len(body.Messages) > 0 && body.Messages[0].Role == "system" {
			system = body.Messages[0].Content
		}
		p.mu.Lock()
		p.systems = append(p.systems, system)
		fails := p.chatFails
		p.mu.Unlock()
		if fails {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":{"message":"Failed to parse tool call arguments as JSON","type":"server_error"}}`)
			return
		}
		content := "fine from this provider"
		if strings.HasPrefix(system, "Classify the user's request") {
			content = `{"intent":"answer","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`
		}
		w.Header().Set("Content-Type", "text/event-stream")
		payload, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"delta": map[string]any{"content": content}}},
			"usage":   map[string]int{"prompt_tokens": 4, "completion_tokens": 2},
		})
		_, _ = io.WriteString(w, "data: "+string(payload)+"\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	})
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	return p
}

func (p *v071Provider) calls() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.systems...)
}

func (p *v071Provider) routerCalls() int {
	n := 0
	for _, s := range p.calls() {
		if strings.HasPrefix(s, "Classify the user's request") {
			n++
		}
	}
	return n
}

func v071Profile(mainURL, fastURL string) config.Profile {
	c := config.Builtin()
	c.Models["good"] = config.Model{Endpoint: mainURL + "/v1", Model: "m"}
	c.Roles.Main = "good"
	c.Roles.Fast = ""
	if fastURL != "" {
		c.Models["fast"] = config.Model{Endpoint: fastURL + "/v1", Model: "m"}
		c.Roles.Fast = "fast"
	}
	c.Roles.Embed = ""
	prof := c
	prof.Name = "default"
	prof.Memory.SessionIdleMinutes = 30
	prof.Agent.BuildThinking = "plan_step"
	return prof
}

func installV071Trace(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	logger, err := trace.Open(t.TempDir(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		trace.Install(nil)
		logger.Close()
	})
	return &buf
}

// A9: the environment snapshot in the system prompt names the session
// workspace, never the folder the process was launched from.
func TestV071SnapshotUsesSessionWorkspace(t *testing.T) {
	launch := t.TempDir()
	project := t.TempDir()
	t.Chdir(launch)
	main := newV071Provider(t, false)
	r := testRunner(t, llm.New(main.srv.URL+"/v1", "m"), autoConfirm{})
	r.Profile = v071Profile(main.srv.URL, "")
	res := r.RunTurn(context.Background(), Request{Text: "hello there", Intent: "answer", Cwd: project, New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	var answerSystem string
	for _, s := range main.calls() {
		if strings.Contains(s, "CWD: ") {
			answerSystem = s
		}
	}
	if answerSystem == "" {
		t.Fatal("no system prompt with a CWD line was sent")
	}
	if !strings.Contains(answerSystem, "CWD: "+project) {
		t.Fatalf("system prompt does not name the session workspace:\n%s", answerSystem)
	}
	if strings.Contains(answerSystem, launch) {
		t.Fatalf("system prompt leaks the launch folder:\n%s", answerSystem)
	}
}

// A10: no fast model configured is a normal setup: the router and the answer
// use main and nothing is reported.
func TestV071NoFastModelIsQuiet(t *testing.T) {
	main := newV071Provider(t, false)
	r := testRunner(t, llm.New(main.srv.URL+"/v1", "m"), autoConfirm{})
	r.Profile = v071Profile(main.srv.URL, "")
	var errB bytes.Buffer
	r.Err = &errB
	res := r.RunTurn(context.Background(), Request{Text: "hello there", Cwd: t.TempDir(), New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d stderr %q", res.ExitCode, errB.String())
	}
	if strings.TrimSpace(errB.String()) != "" {
		t.Fatalf("a profile without a fast model printed %q", errB.String())
	}
}

// A10: a fast model whose host is dead never stops the turn and never shows
// the user anything; main serves the router and the answer.
func TestV071DeadFastModelFallsBackToMain(t *testing.T) {
	main := newV071Provider(t, false)
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	r := testRunner(t, llm.New(main.srv.URL+"/v1", "m"), autoConfirm{})
	r.Profile = v071Profile(main.srv.URL, deadURL)
	r.FastClient = llm.NewFast(deadURL+"/v1", "m")
	var errB bytes.Buffer
	r.Err = &errB
	res := r.RunTurn(context.Background(), Request{Text: "hello there", Cwd: t.TempDir(), New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d stderr %q", res.ExitCode, errB.String())
	}
	if !strings.Contains(res.Answer, "fine from this provider") {
		t.Fatalf("answer %q did not come from main", res.Answer)
	}
	if strings.TrimSpace(errB.String()) != "" {
		t.Fatalf("a dead fast model printed %q", errB.String())
	}
}

// A10: the 0.7.1 evidence. The fast model answers its probe but every chat call
// fails with 500 "Failed to parse tool call arguments as JSON". The router step
// is retried once on main, the trace names the fallback, and the user sees
// nothing.
func TestV071BrokenFastModelRetriesRouterOnMain(t *testing.T) {
	logs := installV071Trace(t)
	main := newV071Provider(t, false)
	fast := newV071Provider(t, true)
	r := testRunner(t, llm.New(main.srv.URL+"/v1", "m"), autoConfirm{})
	r.Profile = v071Profile(main.srv.URL, fast.srv.URL)
	r.FastClient = llm.NewFast(fast.srv.URL+"/v1", "m")
	var errB bytes.Buffer
	r.Err = &errB
	res := r.RunTurn(context.Background(), Request{Text: "hello there", Cwd: t.TempDir(), New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d stderr %q", res.ExitCode, errB.String())
	}
	if fast.routerCalls() == 0 {
		t.Fatal("the fast router was never tried")
	}
	if main.routerCalls() != 1 {
		t.Fatalf("main got %d router calls, want exactly one retry", main.routerCalls())
	}
	if !strings.Contains(logs.String(), "fallback fast -> main") || !strings.Contains(logs.String(), "reason=") {
		t.Fatalf("trace does not name the fallback:\n%s", logs.String())
	}
	if strings.TrimSpace(errB.String()) != "" {
		t.Fatalf("the user saw the fast failure: %q", errB.String())
	}
}

// A10: RAG enabled without an embedding service is lexical search, silently.
func TestV071NoEmbeddingsIsQuiet(t *testing.T) {
	main := newV071Provider(t, false)
	r := testRunner(t, llm.New(main.srv.URL+"/v1", "m"), autoConfirm{})
	prof := v071Profile(main.srv.URL, "")
	prof.RAG.Enabled = true
	r.Profile = prof
	var errB bytes.Buffer
	r.Err = &errB
	res := r.RunTurn(context.Background(), Request{Text: "hello there", Cwd: t.TempDir(), New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d stderr %q", res.ExitCode, errB.String())
	}
	if strings.TrimSpace(errB.String()) != "" {
		t.Fatalf("missing embeddings printed %q", errB.String())
	}
}

// A23: a frontend pre-creates the session (the web page does). When the main
// model fails before the turn starts, that session ends as failed instead of
// staying "active" in the sidebar forever.
func TestV071EarlyModelFailureEndsPrecreatedSession(t *testing.T) {
	main := newV071Provider(t, false)
	svc, guard := newMemoryService(t)
	id := createMemorySession(t, svc)
	r := testRunner(t, llm.New(main.srv.URL+"/v1", "not-served"), autoConfirm{})
	r.Profile = v071Profile(main.srv.URL, "")
	r.Mem = guard
	res := r.RunTurn(context.Background(), Request{Text: "hello there", Intent: "answer", Cwd: t.TempDir(), SessionID: id, New: true})
	if res.ExitCode == 0 {
		t.Fatal("a model the server does not serve must fail the turn")
	}
	sess, err := svc.SessionByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Status != "failed" {
		t.Fatalf("session status %q after an early model failure, want failed", sess.Status)
	}
}
