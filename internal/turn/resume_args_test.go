package turn

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// strictProvider answers from a script and, like llama.cpp, answers HTTP 500
// when any assistant tool call in the request has arguments that are not valid
// JSON. It records the length and validity of every replayed argument string
// (never the content).
type strictProvider struct {
	mu     sync.Mutex
	script []llm.Message
	n      int
	bad    []string
	seen   []int
}

func (p *strictProvider) client(t *testing.T) *llm.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"test","max_model_len":32768}]}`))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Messages []llm.Message `json:"messages"`
		}
		_ = json.Unmarshal(raw, &body)
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, m := range body.Messages {
			for _, tc := range m.ToolCalls {
				p.seen = append(p.seen, len(tc.Function.Arguments))
				if !json.Valid([]byte(tc.Function.Arguments)) {
					p.bad = append(p.bad, fmt.Sprintf("%s: %d bytes", tc.Function.Name, len(tc.Function.Arguments)))
				}
			}
		}
		if len(p.bad) > 0 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":{"message":"Failed to parse tool call arguments as JSON"}}`)
			return
		}
		i := p.n
		if i >= len(p.script) {
			i = len(p.script) - 1
		}
		p.n++
		msg := p.script[i]
		if len(msg.ToolCalls) == 0 && msg.Content != "" {
			w.Header().Set("Content-Type", "text/event-stream")
			payload, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"delta": map[string]any{"content": msg.Content}}}})
			_, _ = io.WriteString(w, "data: "+string(payload)+"\n\ndata: [DONE]\n\n")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": msg}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5},
		})
	}))
	t.Cleanup(srv.Close)
	c := llm.New(srv.URL+"/v1", "test")
	c.PinContext(32768)
	c.SetRetry(0, 0)
	return c
}

// TestSecondQuestionReplaysToolCallArgumentsAsValidJSON: turn 1 makes tool
// calls whose arguments are 150, 250 and 3000 bytes (a shell command, a file
// write and an array); turn 2 of the same session replays them. A provider
// that parses every replayed argument string strictly must accept the request.
func TestSecondQuestionReplaysToolCallArgumentsAsValidJSON(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	svc := session.NewMemory(session.MemoryOptions{})
	id, err := svc.CreateSession(ctx, store.NewSession{Profile: "default", CWD: dir, Mode: "act", Title: "replay"})
	if err != nil {
		t.Fatal(err)
	}
	items := make([]string, 0, 400)
	for len(strings.Join(items, ",")) < 2900 {
		items = append(items, `"item-`+fmt.Sprint(len(items))+`"`)
	}
	array := `{"items":[` + strings.Join(items, ",") + `]}`
	if len(array) < 3000 {
		items = append(items, `"`+strings.Repeat("z", 3000-len(array))+`"`)
		array = `{"items":[` + strings.Join(items, ",") + `]}`
	}
	p := &strictProvider{script: []llm.Message{
		matrixCall("c1", "run_shell", `{"cmd":"echo `+strings.Repeat("a", 135)+`"}`),
		matrixCall("c2", "write_file", `{"path":"note.txt","content":"`+strings.Repeat("b", 218)+`"}`),
		matrixCall("c3", "bulk_import", array),
		matrixCall("f1", "finish", `{"summary":"first done"}`),
		matrixCall("f2", "finish", `{"summary":"second done"}`),
	}}
	r := testRunner(t, p.client(t), autoConfirm{})
	r.Mem = memory.NewGuardService(svc, nil)

	res := r.RunTurn(ctx, Request{Text: "do the first thing", Intent: "act", Yes: true, Cwd: dir, SessionID: id})
	if res.ExitCode != 0 {
		t.Fatalf("turn 1 exit %d", res.ExitCode)
	}
	res = r.RunTurn(ctx, Request{Text: "and now the second thing", Intent: "act", Yes: true, Cwd: dir, SessionID: id})
	if res.ExitCode != 0 {
		t.Fatalf("turn 2 exit %d; provider rejected replayed arguments %v (lengths seen %v)", res.ExitCode, p.bad, p.seen)
	}
	if len(p.bad) > 0 {
		t.Fatalf("invalid replayed arguments: %v", p.bad)
	}
}
