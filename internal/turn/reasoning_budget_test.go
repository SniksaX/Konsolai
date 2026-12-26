package turn

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

type reasoningCall struct {
	router bool
	max    int
	tools  int
	chars  int
	off    bool
}

// reasoningServer is a model that always reasons for need tokens before it
// writes anything: a smaller output budget ends with finish_reason length and
// no text.
type reasoningServer struct {
	mu     sync.Mutex
	need   int
	window int
	calls  []reasoningCall
	url    string
}

func newReasoningServer(t *testing.T, need, window int) *reasoningServer {
	t.Helper()
	s := &reasoningServer{need: need, window: window}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "test", "max_model_len": s.window}}})
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var b struct {
			MaxTokens int                   `json:"max_tokens"`
			Format    json.RawMessage       `json:"response_format"`
			Tools     []any                 `json:"tools"`
			Thinking  struct{ Type string } `json:"thinking"`
		}
		_ = json.Unmarshal(raw, &b)
		call := reasoningCall{router: len(b.Format) > 0, max: b.MaxTokens, tools: len(b.Tools), chars: len(raw), off: b.Thinking.Type == "disabled"}
		s.mu.Lock()
		s.calls = append(s.calls, call)
		need := s.need
		s.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(delta map[string]any, finish any) {
			p, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": finish}}})
			fmt.Fprintf(w, "data: %s\n\n", p)
		}
		if call.off {
			need = 0
		} else {
			send(map[string]any{"reasoning_content": "hmm"}, nil)
		}
		text := "42\n"
		if call.router {
			text = `{"intent":"answer","language":"fr","reason":"question","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`
		}
		if b.MaxTokens < need {
			send(map[string]any{}, "length")
		} else {
			send(map[string]any{"content": text}, "stop")
		}
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL + "/v1"
	return s
}

func (s *reasoningServer) setNeed(n int) {
	s.mu.Lock()
	s.need = n
	s.mu.Unlock()
}

// take returns the calls since the last take.
func (s *reasoningServer) take() []reasoningCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.calls
	s.calls = nil
	return out
}

func answerCalls(calls []reasoningCall) []reasoningCall {
	var out []reasoningCall
	for _, c := range calls {
		if !c.router {
			out = append(out, c)
		}
	}
	return out
}

type noticeSink struct {
	mu      sync.Mutex
	notices []string
}

func (s *noticeSink) Emit(e event.Event) {
	if n, ok := e.(event.Notice); ok {
		s.mu.Lock()
		s.notices = append(s.notices, n.Text)
		s.mu.Unlock()
	}
}

func reasoningRunner(t *testing.T, s *reasoningServer, effort string) (*Runner, *bytes.Buffer, *noticeSink, string) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	t.Chdir(dir)
	client := llm.New(s.url, "test")
	r := testRunner(t, client, autoConfirm{})
	r.Profile = config.Builtin()
	r.Profile.LLM.ReasoningEffort = effort
	r.Profile.Agents.Mode = config.AgentsOff // not about scouts, and the server counts requests
	applyModelOptions(client, r.Profile, r.Profile.Roles.Main)
	errb, sink := &bytes.Buffer{}, &noticeSink{}
	r.Out, r.Err, r.Sink = io.Discard, errb, sink
	return r, errb, sink, dir
}

func TestLowAnswerSurvivesReasoning(t *testing.T) {
	for _, effort := range []string{"", "medium"} {
		t.Run("reasoning_effort="+effort, func(t *testing.T) {
			s := newReasoningServer(t, 1500, 131072)
			r, errb, _, dir := reasoningRunner(t, s, effort)
			res := r.RunTurn(context.Background(), Request{Text: "apres impot ?", Plain: true, Cwd: dir})
			if res.ExitCode != 0 {
				t.Fatalf("exit %d: %s (calls %+v)", res.ExitCode, errb, s.take())
			}
			s.take()
			// The process remembers that the model reasons: one call each now.
			res = r.RunTurn(context.Background(), Request{Text: "et avant impot ?", Plain: true, Cwd: dir})
			calls := s.take()
			if res.ExitCode != 0 || len(calls) != 2 {
				t.Fatalf("second turn exit %d calls %+v", res.ExitCode, calls)
			}
			if got := answerCalls(calls); len(got) != 1 || got[0].max != 600+4096 {
				t.Fatalf("answer calls %+v, want one with 4696", got)
			}
		})
	}
}

func TestContinueAfterReasoningFailure(t *testing.T) {
	s := newReasoningServer(t, 1<<30, 131072)
	r, errb, _, dir := reasoningRunner(t, s, "")
	res := r.RunTurn(context.Background(), Request{Text: "apres impot ?", Plain: true, Cwd: dir})
	if res.ExitCode != 1 || !strings.Contains(errb.String(), "Send \"continue\" to go on") {
		t.Fatalf("exit %d: %s", res.ExitCode, errb)
	}
	got := answerCalls(s.take())
	if len(got) != 3 || got[1].max != 600+32768 {
		t.Fatalf("answer calls %+v, want one with much more room and one that asks to answer now", got)
	}
	s.setNeed(1500)
	res = r.RunTurn(context.Background(), Request{Text: "continue", Plain: true, Cwd: dir})
	got = answerCalls(s.take())
	if res.ExitCode != 0 || res.Intent != "answer" || len(got) != 1 || got[0].tools > 1 {
		t.Fatalf("continue exit %d intent %s calls %+v", res.ExitCode, res.Intent, got)
	}
}

// thinkingOffRunner talks to a model that thinks far too long, but takes the
// word not to.
func thinkingOffRunner(t *testing.T, s *reasoningServer) (*Runner, *bytes.Buffer, string) {
	t.Helper()
	r, errb, _, dir := reasoningRunner(t, s, "")
	name := r.Profile.Roles.Main
	m := r.Profile.Models[name]
	m.ThinkingMode = "enabled"
	r.Profile.Models = map[string]config.Model{name: m}
	applyModelOptions(r.Client, r.Profile, name)
	return r, errb, dir
}

func TestLowEffortAndSmallCallsDoNotThink(t *testing.T) {
	for _, text := range []string{"apres impot ?", "say hi"} {
		s := newReasoningServer(t, 1<<30, 131072)
		r, errb, dir := thinkingOffRunner(t, s)
		req := Request{Text: text, Plain: true, Cwd: dir}
		r.ThinkMode = ThinkNever
		if text == "say hi" {
			req.Intent = "act"
		}
		r.RunTurn(context.Background(), req)
		calls := s.take()
		if len(calls) == 0 {
			t.Fatalf("no call: %s", errb)
		}
		for _, c := range calls {
			if !c.off || c.router && c.max != 160 {
				t.Errorf("%s: %+v, want a call that says not to think", text, c)
			}
		}
	}
}

// A step of a piece of work keeps the model's own way, until its reasoning
// leaves no room for the third time.
func TestWorkStepThinksUntilItLeavesNoRoom(t *testing.T) {
	s := newReasoningServer(t, 1<<30, 131072)
	r, errb, dir := thinkingOffRunner(t, s)
	r.RunTurn(context.Background(), Request{Text: "say hi", Intent: "act", Plain: true, Cwd: dir})
	calls := answerCalls(s.take())
	if len(calls) < 3 || calls[0].off || calls[1].off || !calls[2].off || calls[1].max <= calls[0].max {
		t.Fatalf("calls %+v: %s", calls, errb)
	}
}

func TestRouterFallbackShowsOneNotice(t *testing.T) {
	s := newReasoningServer(t, 1<<30, 131072)
	r, _, sink, dir := reasoningRunner(t, s, "")
	res := r.RunTurn(context.Background(), Request{Text: "merci", Plain: true, Cwd: dir})
	if res.Intent != "answer" {
		t.Fatalf("intent %s", res.Intent)
	}
	n := 0
	for _, text := range sink.notices {
		if strings.Contains(text, "could not classify") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("notices %q", sink.notices)
	}
}

func TestCompactionSurvivesReasoning(t *testing.T) {
	s := newReasoningServer(t, 3000, 131072)
	var msgs []llm.Message
	for i := 0; i < 8; i++ {
		msgs = append(msgs, llm.Message{Role: llm.RoleUser, Content: fmt.Sprint("message ", i)})
	}
	sum, upto, err := CompactMessages(context.Background(), llm.New(s.url, "test"), msgs)
	if err != nil || sum != "42" || upto != 4 {
		t.Fatalf("sum %q upto %d err %v", sum, upto, err)
	}
}

func TestAgentHeadroomAddedOnceInsideTheWindow(t *testing.T) {
	for _, window := range []int{131072, 12000} {
		t.Run(fmt.Sprint(window), func(t *testing.T) {
			s := newReasoningServer(t, 1, window)
			r, errb, _, dir := reasoningRunner(t, s, "medium")
			r.RunTurn(context.Background(), Request{Text: "say hi", Intent: "act", Plain: true, Cwd: dir})
			calls := answerCalls(s.take())
			if len(calls) == 0 {
				t.Fatalf("no call: %s", errb)
			}
			c := calls[0]
			if window == 131072 && c.max != 4096+4096 {
				t.Fatalf("max_tokens %d, want 8192", c.max)
			}
			if window == 12000 && (c.max >= 8192 || c.max < 1 || c.max+1024 > window) {
				t.Fatalf("max_tokens %d does not leave room in a %d window", c.max, window)
			}
		})
	}
}
