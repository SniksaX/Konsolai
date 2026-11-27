package headless_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// scriptedProvider is an OpenAI-compatible fake: router prompts get a fixed
// decision, chat prompts pop the next scripted message. Content replies stream
// as SSE, tool-call replies return JSON.
type scriptedProvider struct {
	mu       sync.Mutex
	decision string
	replies  []llm.Message
	seen     int
}

func newProvider(t *testing.T, decision string, replies ...llm.Message) (*llm.Client, *scriptedProvider, string) {
	t.Helper()
	p := &scriptedProvider{decision: decision, replies: replies}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "test", "max_model_len": 16384}}})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		if strings.Contains(string(body), "Classify the user's request") {
			dec := p.decision
			p.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": dec}}},
				"usage":   map[string]int{"prompt_tokens": 5, "completion_tokens": 2},
			})
			return
		}
		idx := p.seen
		p.seen++
		var msg llm.Message
		if idx < len(p.replies) {
			msg = p.replies[idx]
		}
		p.mu.Unlock()
		if len(msg.ToolCalls) == 0 {
			w.Header().Set("Content-Type", "text/event-stream")
			payload, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"delta": map[string]any{"content": msg.Content}}}})
			_, _ = io.WriteString(w, "data: "+string(payload)+"\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": msg}},
			"usage":   map[string]int{"prompt_tokens": 4, "completion_tokens": 2},
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return llm.New(srv.URL+"/v1", "test"), p, srv.URL + "/v1"
}

// recordingSink records the typed stream and opts into plan events.
type recordingSink struct {
	mu     sync.Mutex
	events []event.Event
}

func (s *recordingSink) Emit(e event.Event) {
	s.mu.Lock()
	s.events = append(s.events, e)
	s.mu.Unlock()
}

func (s *recordingSink) WantsPlanEvents() bool { return true }

func (s *recordingSink) snapshot() []event.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]event.Event(nil), s.events...)
}

// scriptedInteractor answers every question from a queue and records it.
type scriptedInteractor struct {
	mu      sync.Mutex
	answers []interaction.Answer
	asked   []interaction.Question
}

func newScriptedInteractor(answers ...interaction.Answer) *scriptedInteractor {
	return &scriptedInteractor{answers: answers}
}

func (f *scriptedInteractor) Ask(_ context.Context, q interaction.Question) (interaction.Answer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, q)
	if len(f.answers) == 0 {
		return interaction.Answer{Choice: interaction.ChoiceReject}, nil
	}
	ans := f.answers[0]
	f.answers = f.answers[1:]
	return ans, nil
}

func (f *scriptedInteractor) questions() []interaction.Question {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]interaction.Question(nil), f.asked...)
}

// confirmerAdapter adapts the scripted interactor to agent.Confirmer.
type confirmerAdapter struct{ f *scriptedInteractor }

func (a confirmerAdapter) Confirm(summary, preview string) (interaction.Decision, string, error) {
	ans, err := a.f.Ask(context.Background(), interaction.PlanApprovalQuestion(summary, preview))
	return ans.Decision(), "", err
}

func (a confirmerAdapter) ConfirmForced(summary, preview string) (interaction.Decision, string, error) {
	ans, err := a.f.Ask(context.Background(), interaction.OutsidePlanQuestion(summary, preview))
	return ans.Decision(), "", err
}

var _ agent.Confirmer = confirmerAdapter{}

// fakeTool is a deterministic tool for tool call scenarios.
type fakeTool struct {
	name    string
	kind    tools.ActionKind
	summary string
	output  string
	mcp     string
}

func (t fakeTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Type: "function", Function: llm.FunctionSpec{
		Name: t.name, Description: "fake tool",
		Parameters: json.RawMessage(`{"type":"object","properties":{}}`),
	}}
}

func (t fakeTool) Prepare(string) (tools.Action, error) { return fakeAction{t}, nil }

type fakeAction struct{ t fakeTool }

func (a fakeAction) Summary() string        { return a.t.summary }
func (a fakeAction) Preview() string        { return a.t.summary }
func (a fakeAction) Kind() tools.ActionKind { return a.t.kind }
func (a fakeAction) Run(context.Context) (tools.Result, error) {
	return tools.Result{Output: a.t.output, Meta: a.t.output}, nil
}

// MCPServer makes the fake bridge-shaped: the agent counts it as an MCP call.
func (a fakeAction) MCPServer() string { return a.t.mcp }

func toolCall(id, name, args string) llm.ToolCall {
	return llm.ToolCall{ID: id, Type: "function", Function: llm.FunctionCall{Name: name, Arguments: args}}
}

func assistant(calls ...llm.ToolCall) llm.Message {
	return llm.Message{Role: llm.RoleAssistant, ToolCalls: calls}
}

func planCall(summary string, files ...string) llm.Message {
	body, _ := json.Marshal(map[string]any{"summary": summary, "steps": []string{"step one"}, "files": files})
	return assistant(toolCall("plan-1", "propose_plan", string(body)))
}

func finishCall() llm.Message {
	return assistant(toolCall("finish-1", "finish", `{"summary":"done"}`))
}

func contentMessage(text string) llm.Message {
	return llm.Message{Role: llm.RoleAssistant, Content: text}
}

var _ = event.TurnStarted{}
