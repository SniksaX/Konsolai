package turn

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
)

// flakyModel answers each call with the next of its answers, and every later one
// with the last. An answer that ends in cutHere drops the connection there.
type flakyModel struct {
	mu      sync.Mutex
	answers []string
	bodies  []string
}

const cutHere = "<cut>"

// serverSays stands between the status and the body of an answer that is an error.
const serverSays = "<status>"

const (
	broken     = "500" + serverSays + `{"error":{"message":"Internal error","type":"server_error"}}`
	overloaded = "529" + serverSays + `{"error":{"message":"Overloaded","type":"overloaded_error"}}`
)

// say, half and call are one streamed answer: a whole text, the start of a text
// and a tool call.
func say(text string) string {
	return sseDelta(map[string]any{"content": text}, "") + sseDelta(map[string]any{}, "stop") + "data: [DONE]\n\n"
}

func half(text string) string { return sseDelta(map[string]any{"content": text}, "") + cutHere }

func call(m llm.Message) string {
	return callStart(m) + sseDelta(map[string]any{}, "tool_calls") + "data: [DONE]\n\n"
}

// callStart is a tool call with all its arguments, but without its end.
func callStart(m llm.Message) string {
	c := m.ToolCalls[0]
	return sseDelta(map[string]any{"tool_calls": []map[string]any{{"index": 0, "id": c.ID, "type": "function",
		"function": map[string]any{"name": c.Function.Name, "arguments": c.Function.Arguments}}}}, "")
}

func sseDelta(delta map[string]any, finish string) string {
	choice := map[string]any{"delta": delta}
	if finish != "" {
		choice["finish_reason"] = finish
	}
	raw, _ := json.Marshal(map[string]any{"choices": []map[string]any{choice}})
	return "data: " + string(raw) + "\n\n"
}

func (m *flakyModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/models") {
		_, _ = io.WriteString(w, `{"data":[{"id":"test"}]}`)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	m.mu.Lock()
	k := min(len(m.bodies), len(m.answers)-1)
	m.bodies = append(m.bodies, string(raw))
	answer, cut := strings.CutSuffix(m.answers[k], cutHere)
	m.mu.Unlock()
	if status, body, ok := strings.Cut(answer, serverSays); ok {
		code, _ := strconv.Atoi(status)
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
		return
	}
	if answer != "" {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, answer)
		w.(http.Flusher).Flush()
	}
	if cut {
		panic(http.ErrAbortHandler)
	}
}

func (m *flakyModel) client(t *testing.T) *llm.Client {
	t.Helper()
	c := m.plain(t)
	c.PinContext(32768)
	return c
}

// plain is a client whose settings say nothing about the window.
func (m *flakyModel) plain(t *testing.T) *llm.Client {
	t.Helper()
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	c := llm.New(srv.URL+"/v1", "test")
	c.SetRetry(3, time.Millisecond)
	return c
}

func (s *traceSink) retries() (out []string) {
	for _, e := range s.snapshot() {
		if r, ok := e.(event.ModelRetry); ok {
			out = append(out, fmt.Sprintf("%d of %d: %s", r.Attempt, r.Of, r.Reason))
		}
	}
	return out
}

func answerRunner(t *testing.T, m *flakyModel) (*Runner, *session.Memory, *traceSink, *strings.Builder) {
	t.Helper()
	r := testRunner(t, m.client(t), autoConfirm{})
	mem, sink, errs := session.NewMemory(session.MemoryOptions{}), &traceSink{}, &strings.Builder{}
	r.Mem, r.Sink, r.Err = memory.NewGuardService(mem, nil), sink, errs
	return r, mem, sink, errs
}

// The answer breaks off twice. The half answers are thrown away: the session
// keeps the whole one alone.
func TestAnswerAfterDroppedConnections(t *testing.T) {
	m := &flakyModel{answers: []string{cutHere, half("The capital is Ly"), say("The capital is Paris.")}}
	r, mem, sink, _ := answerRunner(t, m)
	res := r.RunTurn(context.Background(), Request{Text: "capital of France?", Intent: "answer", Cwd: t.TempDir(), New: true})
	if res.ExitCode != 0 || res.Answer != "The capital is Paris." || res.GoOn {
		t.Fatalf("%+v", res)
	}
	if got := strings.Join(sink.retries(), "\n"); got != "1 of 3: the connection to the provider dropped\n2 of 3: the connection to the provider dropped" {
		t.Errorf("tries %q", got)
	}
	msgs, err := mem.LoadMessages(context.Background(), res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range msgs {
		if strings.Contains(msg.Content, "is Ly") {
			t.Errorf("the half answer was stored: %q", msg.Content)
		}
	}
}

func TestAnswerWhenTheConnectionStaysAway(t *testing.T) {
	m := &flakyModel{answers: []string{half("The capital is Ly")}}
	r, _, _, errs := answerRunner(t, m)
	res := r.RunTurn(context.Background(), Request{Text: "capital of France?", Intent: "answer", Cwd: t.TempDir(), New: true})
	if res.ExitCode != 1 || !res.GoOn || strings.Contains(res.Answer, "Ly") || len(m.bodies) != 4 {
		t.Fatalf("%+v after %d calls", res, len(m.bodies))
	}
	if got := errs.String(); !strings.Contains(got, "the connection to the provider dropped and did not come back") ||
		!strings.Contains(got, `Send "continue" to go on.`) || strings.Contains(got, "EOF") {
		t.Errorf("message %q", got)
	}
}

// A model that only thinks, at every try, leaves the same question to go on with.
func TestAnswerWhenTheModelOnlyThinks(t *testing.T) {
	m := &flakyModel{answers: []string{sseDelta(map[string]any{"reasoning_content": "hmm"}, "") + sseDelta(map[string]any{}, "length") + "data: [DONE]\n\n"}}
	r, _, _, errs := answerRunner(t, m)
	res := r.RunTurn(context.Background(), Request{Text: "capital of France?", Intent: "answer", Cwd: t.TempDir(), New: true})
	if res.ExitCode != 1 || !res.GoOn || !strings.Contains(errs.String(), "spent all its output on reasoning") {
		t.Fatalf("%+v\n%s", res, errs)
	}
}

// The server has a problem at every try. The message is one short sentence
// first, and the same question can go on.
func TestAnswerWhenTheServerHasAProblem(t *testing.T) {
	for _, answer := range []string{broken, overloaded} {
		m := &flakyModel{answers: []string{answer}}
		r, _, sink, errs := answerRunner(t, m)
		res := r.RunTurn(context.Background(), Request{Text: "capital of France?", Intent: "answer", Cwd: t.TempDir(), New: true})
		if res.ExitCode != 1 || !res.GoOn || len(m.bodies) != 4 || len(sink.retries()) != 3 {
			t.Fatalf("%+v after %d calls", res, len(m.bodies))
		}
		if got := errs.String(); !strings.Contains(got, `konsolai: the model server is not available right now. The work so far stays. Send "continue" to go on. (HTTP `+answer[:3]) || strings.Contains(got, "{") {
			t.Errorf("message %q", got)
		}
	}
}

// Nobody knows the window: the session says it once, and another session again.
func TestUnknownWindowIsSaidOnce(t *testing.T) {
	m := &flakyModel{answers: []string{say("Paris.")}}
	r, _, sink, _ := answerRunner(t, m)
	r.Client = m.plain(t)
	r.Profile.Roles.Main = "ds"
	said := func() (n int) {
		for _, e := range sink.snapshot() {
			if no, ok := e.(event.Notice); ok && strings.Contains(no.Text, "The context window of the model ds is not known") {
				if !strings.Contains(no.Text, "32,768 tokens") || !strings.Contains(no.Text, "/set model context ds <tokens>") {
					t.Errorf("notice %q", no.Text)
				}
				n++
			}
		}
		return n
	}
	req := Request{Text: "capital of France?", Intent: "answer", Cwd: t.TempDir(), New: true}
	req.SessionID = r.RunTurn(context.Background(), req).SessionID
	req.New = false
	r.RunTurn(context.Background(), req)
	if said() != 1 {
		t.Fatalf("said %d times in one session", said())
	}
	r.RunTurn(context.Background(), Request{Text: "capital of Spain?", Intent: "answer", Cwd: t.TempDir(), New: true})
	if said() != 2 {
		t.Fatalf("said %d times in two sessions", said())
	}
	r.Client = m.plain(t)
	r.Client.SetProviderWindow(128000)
	r.RunTurn(context.Background(), Request{Text: "capital of Italy?", Intent: "answer", Cwd: t.TempDir(), New: true})
	if said() != 2 {
		t.Fatal("said it although the provider is known")
	}
}
