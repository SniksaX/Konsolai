package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// builtWeb is one running `konsolai web` child and a client signed in to it.
type builtWeb struct {
	t      *testing.T
	ctx    context.Context
	cmd    *exec.Cmd
	client *http.Client
	base   string
	key    string
}

func startBuiltWeb(t *testing.T, xdg, project string, env ...string) *builtWeb {
	t.Helper()
	return startBuiltWebTo(t, nil, xdg, project, env...)
}

// startBuiltWebTo also writes what the program says on stderr to errs.
func startBuiltWebTo(t *testing.T, errs io.Writer, xdg, project string, env ...string) *builtWeb {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), scaledTestWait(60*time.Second))
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, e2eKonsolai(t), "web", "--no-open")
	cmd.Dir = project
	cmd.Env = append(e2eChildEnv(t, xdg), env...)
	cmd.Stderr = errs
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
	w := &builtWeb{t: t, ctx: ctx, cmd: cmd, client: &http.Client{}, base: "http://" + page.Host}
	code, body := w.call(http.MethodPost, "/api/key", `{"token":"`+strings.TrimPrefix(page.Fragment, "token=")+`"}`)
	var got struct {
		Key string `json:"key"`
	}
	if json.Unmarshal([]byte(body), &got) != nil || got.Key == "" {
		t.Fatalf("sign in: %d", code)
	}
	w.key = got.Key
	return w
}

func (w *builtWeb) call(method, path, body string) (int, string) {
	w.t.Helper()
	req, err := http.NewRequestWithContext(w.ctx, method, w.base+path, strings.NewReader(body))
	if err != nil {
		w.t.Fatal("bad request")
	}
	req.Header.Set("Origin", w.base)
	req.Header.Set("X-Konsolai-Key", w.key)
	resp, err := w.client.Do(req)
	if err != nil {
		w.t.Fatalf("%s %s failed", method, path)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

// saveModel is the first-run setup: it writes the config of the empty profile.
func (w *builtWeb) saveModel(endpoint string) {
	w.t.Helper()
	body := fmt.Sprintf(`{"setup":true,"name":"local","model":"test","endpoint":%q}`, endpoint)
	if code, reply := w.call(http.MethodPost, "/api/config/models", body); code != http.StatusOK {
		w.t.Fatalf("save: %d %s", code, reply)
	}
}

func (w *builtWeb) startTurn(session, intent, text string) (turnID, sessionID string) {
	w.t.Helper()
	raw, _ := json.Marshal(map[string]string{
		"text": text, "intent": intent, "model": "main", "session_id": session, "approval": "all_safe", "effort": "low",
	})
	code, body := w.call(http.MethodPost, "/api/turns", string(raw))
	var started struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	if json.Unmarshal([]byte(body), &started) != nil || started.TurnID == "" || started.SessionID == "" {
		w.t.Fatalf("turn: %d %s", code, body)
	}
	return started.TurnID, started.SessionID
}

// finish reads the turn's events until the stream closes.
func (w *builtWeb) finish(turnID string) string {
	w.t.Helper()
	_, stream := w.call(http.MethodGet, "/events?turn="+turnID, "")
	return stream
}

type storedSession struct {
	Status   string `json:"status"`
	Reason   string `json:"last_reason"`
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
	Actions []struct {
		Tool string `json:"tool"`
	} `json:"actions"`
	Changes []struct {
		Path string `json:"path"`
		Diff string `json:"diff"`
	} `json:"file_changes"`
	raw string
}

// reload reads the session the way a reloaded page does.
func (w *builtWeb) reload(id string) storedSession {
	w.t.Helper()
	code, body := w.call(http.MethodGet, "/api/sessions/"+id, "")
	s := storedSession{raw: body}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &s) != nil {
		w.t.Fatalf("session: %d %s", code, body)
	}
	return s
}

func (s storedSession) answers() []string {
	var out []string
	for _, m := range s.Messages {
		if m.Role == "assistant" && m.Content != "" {
			out = append(out, m.Content)
		}
	}
	return out
}

// noDatabaseProvider is a model whose behaviour follows the last user message.
type noDatabaseProvider struct {
	*httptest.Server
	mu       sync.Mutex
	requests []string
	hanging  chan struct{}
	secret   string
}

func newNoDatabaseProvider(t *testing.T) *noDatabaseProvider {
	p := &noDatabaseProvider{hanging: make(chan struct{}, 8), secret: "sk-" + strings.Repeat("Q7", 20)}
	p.Server = httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(p.Close)
	return p
}

func (p *noDatabaseProvider) serve(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.URL.Path, "models") {
		fmt.Fprint(w, `{"data":[{"id":"test","max_model_len":32768}]}`)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	var req struct {
		Stream   bool `json:"stream"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(raw, &req)
	p.mu.Lock()
	p.requests = append(p.requests, string(raw))
	p.mu.Unlock()
	last, toolDone := "", false
	for _, m := range req.Messages {
		if m.Role == "user" {
			last, toolDone = m.Content, false
		}
		toolDone = toolDone || m.Role == "tool"
	}
	if strings.Contains(last, "please fail") {
		http.Error(w, `{"error":{"message":"the model broke"}}`, http.StatusBadRequest)
		return
	}
	if !req.Stream {
		fmt.Fprint(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":"{}"},"finish_reason":"stop"}]}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(delta map[string]any, finish any) {
		b, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"index": 0, "delta": delta, "finish_reason": finish}}})
		fmt.Fprintf(w, "data: %s\n\n", b)
		w.(http.Flusher).Flush()
	}
	tool := func(name string, args map[string]string) {
		b, _ := json.Marshal(args)
		send(map[string]any{"role": "assistant", "tool_calls": []map[string]any{{
			"index": 0, "id": "call_" + name, "type": "function",
			"function": map[string]any{"name": name, "arguments": string(b)},
		}}}, nil)
		send(map[string]any{}, "tool_calls")
	}
	switch {
	case strings.Contains(last, "please hang"):
		send(map[string]any{"content": "a partial "}, nil)
		p.hanging <- struct{}{}
		<-r.Context().Done()
		return
	case strings.Contains(last, "please write") && !toolDone:
		tool("write_file", map[string]string{"path": "note.txt", "content": "hello\nAPI_KEY=" + p.secret + "\n"})
	case strings.Contains(last, "please write"):
		tool("finish", map[string]string{"summary": "ANSWER-MARK wrote the note"})
	case strings.Contains(last, "second question"):
		send(map[string]any{"content": "ANSWER-MARK two"}, "stop")
	default:
		send(map[string]any{"content": "ANSWER-MARK one"}, "stop")
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

// TestWebWithoutDatabaseKeepsTheSession starts from an empty config directory
// and no database: what a turn produced must still be there after a reload.
func TestWebWithoutDatabaseKeepsTheSession(t *testing.T) {
	provider := newNoDatabaseProvider(t)
	xdg, project := t.TempDir(), t.TempDir()
	web := startBuiltWeb(t, xdg, project)
	web.saveModel(provider.URL + "/v1")

	t.Run("answer and follow-up", func(t *testing.T) {
		web.t = t
		id, session := web.startTurn("", "answer", "first question")
		web.finish(id)
		if got := web.reload(session).answers(); len(got) != 1 || got[0] != "ANSWER-MARK one" {
			t.Fatalf("answers after a reload: %q", got)
		}
		id, again := web.startTurn(session, "answer", "second question")
		web.finish(id)
		s := web.reload(session)
		if got := s.answers(); again != session || len(got) != 2 || got[1] != "ANSWER-MARK two" {
			t.Fatalf("answers after two turns: %q", got)
		}
		provider.mu.Lock()
		last := provider.requests[len(provider.requests)-1]
		provider.mu.Unlock()
		if !strings.Contains(last, "first question") || !strings.Contains(last, "ANSWER-MARK one") {
			t.Fatal("the second model request does not carry the first exchange")
		}
		if _, body := web.call(http.MethodGet, "/api/sessions", ""); !strings.Contains(body, session) || !strings.Contains(body, "first question") {
			t.Fatalf("session list: %s", body)
		}
		if _, body := web.call(http.MethodGet, "/api/sessions/"+session+"/trajectory", ""); strings.Count(body, "ANSWER-MARK") < 2 {
			t.Fatalf("trajectory: %s", body)
		}
	})
	t.Run("tool call", func(t *testing.T) {
		web.t = t
		// The default flow would end with a question where there is a sandbox and
		// without one where there is none. This test is about the stored session.
		if code, reply := web.call(http.MethodPost, "/api/config", `{"key":"agent.flow","value":"plan_first"}`); code != http.StatusOK {
			t.Fatalf("flow: %d %s", code, reply)
		}
		id, session := web.startTurn("", "act", "please write a note")
		stream := web.finish(id)
		s := web.reload(session)
		tools := []string{}
		for _, a := range s.Actions {
			tools = append(tools, a.Tool)
		}
		if len(tools) == 0 || tools[0] != "write_file" {
			t.Fatalf("stored actions %q\n%s", tools, stream)
		}
		if len(s.Changes) != 1 || !strings.HasSuffix(s.Changes[0].Path, "note.txt") || !strings.Contains(s.Changes[0].Diff, "hello") {
			t.Fatalf("stored changes %+v", s.Changes)
		}
		if got := s.answers(); len(got) == 0 || got[len(got)-1] != "ANSWER-MARK wrote the note" {
			t.Fatalf("answers %q", got)
		}
		_, trajectory := web.call(http.MethodGet, "/api/sessions/"+session+"/trajectory", "")
		if !strings.Contains(trajectory, "write_file") {
			t.Fatalf("trajectory without the tool call: %s", trajectory)
		}
		if strings.Contains(s.raw, provider.secret) || strings.Contains(trajectory, provider.secret) {
			t.Fatal("the stored session shows a secret")
		}
	})
	t.Run("failed", func(t *testing.T) {
		web.t = t
		id, session := web.startTurn("", "answer", "first question")
		web.finish(id)
		id, _ = web.startTurn(session, "answer", "please fail")
		web.finish(id)
		s := web.reload(session)
		if got := s.answers(); len(got) == 0 || got[0] != "ANSWER-MARK one" {
			t.Fatalf("the earlier answer is gone: %q", got)
		}
		if s.Status != "failed" || s.Reason == "" || !strings.Contains(s.raw, "please fail") {
			t.Fatalf("status %q reason %q", s.Status, s.Reason)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		web.t = t
		id, session := web.startTurn("", "answer", "first question")
		web.finish(id)
		id, _ = web.startTurn(session, "answer", "please hang")
		select {
		case <-provider.hanging:
		case <-web.ctx.Done():
			t.Fatal("the model was not called")
		}
		if code, body := web.call(http.MethodPost, "/api/turns/"+id+"/cancel", ""); code != http.StatusNoContent {
			t.Fatalf("cancel: %d %s", code, body)
		}
		web.finish(id)
		s := web.reload(session)
		if got := s.answers(); len(got) == 0 || got[0] != "ANSWER-MARK one" || !strings.Contains(s.raw, "please hang") {
			t.Fatalf("messages after a cancel: %s", s.raw)
		}
		if s.Status == "active" {
			t.Fatal("the cancelled session is still active")
		}
	})
	t.Run("model facts answer", func(t *testing.T) {
		web.t = t
		id, session := web.startTurn("", "", "which model are you?")
		web.finish(id)
		if s := web.reload(session); len(s.answers()) != 1 || s.Status != "finished" {
			t.Fatalf("status %q answers %q", s.Status, s.answers())
		}
	})
	t.Run("stats say they need the database", func(t *testing.T) {
		web.t = t
		if _, body := web.call(http.MethodPost, "/api/commands/run", `{"name":"stats"}`); !strings.Contains(body, "stats need the database") {
			t.Fatalf("stats: %s", body)
		}
	})

	// Nothing of the conversation may reach the disk.
	for _, root := range []string{xdg, project} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return err
			}
			body, err := os.ReadFile(path)
			for _, mark := range []string{"ANSWER-MARK", "first question", "which model are you"} {
				if bytes.Contains(body, []byte(mark)) {
					t.Errorf("%s holds conversation text", filepath.Base(path))
				}
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
