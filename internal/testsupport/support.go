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
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// scriptedReplyControl is one armed behaviour for a content reply: stay silent
// until released (or for a bounded delay), or answer with an HTTP error.
type scriptedReplyControl struct {
	hold   <-chan struct{}
	delay  time.Duration
	status int
	// arrived, when set, is closed once the request this control applies to
	// has reached the provider, so a test can act on an in-flight call.
	arrived chan<- struct{}
}

// scriptedSilenceCap bounds every scripted silence, so a test that never
// releases the reply fails at its own deadline instead of hanging the suite.
const scriptedSilenceCap = 20 * time.Second

// ScriptedProvider is an OpenAI-compatible fake: router prompts get a fixed
// decision, chat prompts pop the next scripted message. Content replies stream
// as SSE, tool-call replies return JSON. A test can arm one reply to stay
// silent, run late or fail, which is how a slow local model and a broken
// provider are reproduced without real sleeps.
type ScriptedProvider struct {
	mu       sync.Mutex
	decision string
	replies  []llm.Message
	controls []scriptedReplyControl
	seen     int
	requests int
	// chats keeps the decoded model messages of every non-router chat request,
	// in order, so a test can assert exactly what the core sent to the model.
	chats [][]llm.Message
}

// HoldNextReply keeps the next content reply silent until release is closed (or
// the request is cancelled). The wait is bounded by scriptedSilenceCap.
func (p *ScriptedProvider) HoldNextReply(release <-chan struct{}) {
	p.arm(scriptedReplyControl{hold: release})
}

// HoldNextReplyNotify is HoldNextReply that also closes arrived when the held
// request reaches the provider: a test that cancels the held call can wait for
// it first, so the hold is never left armed for a later turn.
func (p *ScriptedProvider) HoldNextReplyNotify(release <-chan struct{}, arrived chan<- struct{}) {
	p.arm(scriptedReplyControl{hold: release, arrived: arrived})
}

// DelayNextReply makes the next content reply answer after d, bounded by the
// request context and scriptedSilenceCap.
func (p *ScriptedProvider) DelayNextReply(d time.Duration) {
	p.arm(scriptedReplyControl{delay: d})
}

// FailNextReply makes the next content reply answer with an HTTP error status.
func (p *ScriptedProvider) FailNextReply(status int) {
	p.arm(scriptedReplyControl{status: status})
}

func (p *ScriptedProvider) arm(c scriptedReplyControl) {
	p.mu.Lock()
	p.controls = append(p.controls, c)
	p.mu.Unlock()
}

// ClearControls drops every armed control, so a test can move from a failing
// turn to a succeeding retry without arming an exact attempt count.
func (p *ScriptedProvider) ClearControls() {
	p.mu.Lock()
	p.controls = nil
	p.mu.Unlock()
}

// takeControl pops the control armed for the next content reply.
func (p *ScriptedProvider) takeControl() scriptedReplyControl {
	if len(p.controls) == 0 {
		return scriptedReplyControl{}
	}
	c := p.controls[0]
	p.controls = p.controls[1:]
	return c
}

// waitReply blocks for one scripted control and reports whether the reply may
// be written (false when the request was cancelled while waiting).
func waitReply(r *http.Request, c scriptedReplyControl) bool {
	if c.hold == nil && c.delay <= 0 {
		return true
	}
	var delayed <-chan time.Time
	if c.delay > 0 {
		d := c.delay
		if d > scriptedSilenceCap {
			d = scriptedSilenceCap
		}
		timer := time.NewTimer(d)
		defer timer.Stop()
		delayed = timer.C
	}
	select {
	case <-r.Context().Done():
		return false
	case <-delayed:
		return true
	case <-c.hold:
		return true
	}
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
		var request struct {
			Messages []llm.Message `json:"messages"`
		}
		if err := json.Unmarshal(body, &request); err == nil {
			p.chats = append(p.chats, request.Messages)
		}
		control := p.takeControl()
		p.mu.Unlock()
		if control.arrived != nil {
			close(control.arrived)
		}
		if control.status != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(control.status)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": "scripted provider error"}})
			return
		}
		if !waitReply(r, control) {
			return
		}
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

// ChatRequests returns the decoded messages of every non-router chat request in
// order (copy), so a test can assert what the core sent to the model.
func (p *ScriptedProvider) ChatRequests() [][]llm.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([][]llm.Message, len(p.chats))
	for i, msgs := range p.chats {
		out[i] = append([]llm.Message(nil), msgs...)
	}
	return out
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

func (a ConfirmerAdapter) ConfirmPlan(summary, preview string) (interaction.Decision, string, error) {
	ans, err := a.f.Ask(context.Background(), interaction.PlanApprovalQuestion(summary, preview))
	if err != nil {
		return interaction.Cancelled, "", err
	}
	return ans.Decision(), "", nil
}

func (a ConfirmerAdapter) Confirm(summary, preview string) (interaction.Decision, string, error) {
	ans, err := a.f.Ask(context.Background(), interaction.PlanApprovalQuestion(summary, preview))
	return ans.Decision(), "", err
}

func (a ConfirmerAdapter) ConfirmForced(summary, preview string) (interaction.Decision, string, error) {
	ans, err := a.f.Ask(context.Background(), interaction.OutsidePlanQuestion(summary, preview))
	return ans.Decision(), "", err
}

// ConfirmSensitive and AskQuestion ask the scripted interactor too, so a test
// sees every question of a turn.
func (a ConfirmerAdapter) ConfirmSensitive(summary, preview string) (interaction.Decision, string, error) {
	ans, err := a.f.Ask(context.Background(), interaction.SensitiveWriteQuestion(summary, preview))
	return ans.Decision(), "", err
}

func (a ConfirmerAdapter) AskQuestion(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	return a.f.Ask(ctx, q)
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
