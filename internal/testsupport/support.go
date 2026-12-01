package testsupport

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

// ScriptedProvider is an OpenAI-compatible fake: router prompts get a fixed
// decision, chat prompts pop the next scripted message. Content replies stream
// as SSE, tool-call replies return JSON.
type ScriptedProvider struct {
	mu       sync.Mutex
	decision string
	replies  []llm.Message
	seen     int
	requests int
}

func NewProvider(t *testing.T, decision string, replies ...llm.Message) (*llm.Client, *ScriptedProvider, string) {
	t.Helper()
	p := &ScriptedProvider{decision: decision, replies: replies}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "test", "max_model_len": 16384}}})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		p.requests++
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

// Calls reports how many chat-completion requests the provider served.
func (p *ScriptedProvider) Calls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.requests
}

// RecordingSink records the typed stream and opts into plan events.
type RecordingSink struct {
	mu     sync.Mutex
	events []event.Event
}

func (s *RecordingSink) Emit(e event.Event) {
	s.mu.Lock()
	s.events = append(s.events, e)
	s.mu.Unlock()
}

func (s *RecordingSink) WantsPlanEvents() bool { return true }

func (s *RecordingSink) Snapshot() []event.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]event.Event(nil), s.events...)
}

// ScriptedInteractor answers every question from a queue and records it.
type ScriptedInteractor struct {
	mu      sync.Mutex
	answers []interaction.Answer
	asked   []interaction.Question
}

func NewScriptedInteractor(answers ...interaction.Answer) *ScriptedInteractor {
	return &ScriptedInteractor{answers: answers}
}

func (f *ScriptedInteractor) Ask(_ context.Context, q interaction.Question) (interaction.Answer, error) {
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

func (f *ScriptedInteractor) Questions() []interaction.Question {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]interaction.Question(nil), f.asked...)
}

// ConfirmerAdapter adapts the scripted interactor to agent.Confirmer.
type ConfirmerAdapter struct{ f *ScriptedInteractor }

func (a ConfirmerAdapter) Confirm(summary, preview string) (interaction.Decision, string, error) {
	ans, err := a.f.Ask(context.Background(), interaction.PlanApprovalQuestion(summary, preview))
	return ans.Decision(), "", err
}

func (a ConfirmerAdapter) ConfirmForced(summary, preview string) (interaction.Decision, string, error) {
	ans, err := a.f.Ask(context.Background(), interaction.OutsidePlanQuestion(summary, preview))
	return ans.Decision(), "", err
}

// NewConfirmerAdapter adapts a scripted interactor to agent.Confirmer.
func NewConfirmerAdapter(f *ScriptedInteractor) ConfirmerAdapter { return ConfirmerAdapter{f: f} }

var _ agent.Confirmer = ConfirmerAdapter{}

// FakeTool is a deterministic tool for tool call scenarios.
type FakeTool struct {
	Name    string
	Kind    tools.ActionKind
	Summary string
	Output  string
	MCP     string
}

// NewFakeTool builds one deterministic fake tool.
func NewFakeTool(name string, kind tools.ActionKind, summary, output, mcp string) FakeTool {
	return FakeTool{Name: name, Kind: kind, Summary: summary, Output: output, MCP: mcp}
}

func (t FakeTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Type: "function", Function: llm.FunctionSpec{
		Name: t.Name, Description: "fake tool",
		Parameters: json.RawMessage(`{"type":"object","properties":{}}`),
	}}
}

func (t FakeTool) Prepare(string) (tools.Action, error) { return FakeAction{t}, nil }

type FakeAction struct{ t FakeTool }

func (a FakeAction) Summary() string        { return a.t.Summary }
func (a FakeAction) Preview() string        { return a.t.Summary }
func (a FakeAction) Kind() tools.ActionKind { return a.t.Kind }
func (a FakeAction) Run(context.Context) (tools.Result, error) {
	return tools.Result{Output: a.t.Output, Meta: a.t.Output}, nil
}

// MCPServer makes the fake bridge-shaped: the agent counts it as an MCP call.
func (a FakeAction) MCPServer() string { return a.t.MCP }

func ToolCall(id, name, args string) llm.ToolCall {
	return llm.ToolCall{ID: id, Type: "function", Function: llm.FunctionCall{Name: name, Arguments: args}}
}

func Assistant(calls ...llm.ToolCall) llm.Message {
	return llm.Message{Role: llm.RoleAssistant, ToolCalls: calls}
}

func PlanCall(summary string, files ...string) llm.Message {
	body, _ := json.Marshal(map[string]any{"summary": summary, "steps": []string{"step one"}, "files": files})
	return Assistant(ToolCall("plan-1", "propose_plan", string(body)))
}

func FinishCall() llm.Message {
	return Assistant(ToolCall("finish-1", "finish", `{"summary":"done"}`))
}

func ContentMessage(text string) llm.Message {
	return llm.Message{Role: llm.RoleAssistant, Content: text}
}

var _ = event.TurnStarted{}
