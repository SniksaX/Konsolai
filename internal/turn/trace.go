package turn

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/store"
)

// The deeper-trajectory recorder (F9): one stored row per model call, plus the
// live model_call frame for a page sink that opted into the live events. The
// rule for turn/step is the one the trajectory API documents:
//
//   - a turn is 1-based and starts at each stored user message; the number of
//     stored user messages is the turn the calls belong to;
//   - a step is 1-based within the turn and advances once per stored assistant
//     message (the visible result of one logical model call). Tool results and
//     the actions performed in a step belong to that step.
//
// The client callback pushes the measured trace; the session recorder's
// assistant-message hook consumes it, so a call whose message is discarded
// (a failed or retried attempt) never becomes a trajectory row, while every
// completed call still reaches the live stream.

// trajectoryTrace is the per-turn recorder. It is created after the session id
// is known and dropped when the turn ends; nil means the turn records nothing
// (no session service: memory off).
type trajectoryTrace struct {
	mu        sync.Mutex
	mem       *memory.Guard
	sessionID string
	sink      event.Sink
	timeout   time.Duration

	pending *llm.CallTrace
	turn    int
	step    int
	// window gives the model's context window (v0.8.3), sent on each model_call
	// frame for the page's context fill. A remote model is asked for its size by
	// its first call, so each call reads it again.
	window func() int
	// agentSteps counts each scout's stored calls of this turn (v0.9.0).
	agentSteps map[string]int
	// shared tells what the shared files of the project take in a call of the
	// lead; nil without a project.
	shared func() *int
}

// beginTrajectory arms the recorder for this turn. A live page sink keeps the
// recorder armed even when no session service is available (history not saved):
// the model_call frames still reach the page, while no rows are stored. With
// neither a sink nor a service it returns nil and the turn records nothing,
// exactly like the turn stats.
func (r *Runner) beginTrajectory(sessionID string) *trajectoryTrace {
	if r == nil {
		return nil
	}
	live := r.Sink != nil && event.WantsLiveEvents(r.Sink)
	mem := r.mem()
	if !live && mem.Service() == nil {
		return nil
	}
	return &trajectoryTrace{
		mem:       mem,
		sessionID: sessionID,
		sink:      r.Sink,
		timeout:   r.statsInsertTimeout(),
	}
}

// callTrace returns the client callback of the running turn, or nil when no
// recorder is armed.
func (r *Runner) callTrace() func(llm.CallTrace) {
	if r == nil {
		return nil
	}
	trace := r.trace.Load()
	if trace == nil {
		return nil
	}
	return trace.onCall
}

// endTrajectory drops the recorder; a pending trace of a discarded final call
// is simply forgotten.
func (r *Runner) endTrajectory() {
	if r == nil {
		return
	}
	r.trace.Store(nil)
}

// onCall receives one completed model call from the client trace callback.
// Every completed call reaches a live page sink; only a call that produced a
// stored assistant message becomes a row (onAssistantMessage).
func (t *trajectoryTrace) onCall(trace llm.CallTrace) {
	if t == nil {
		return
	}
	t.mu.Lock()
	cp := trace
	t.pending = &cp
	sink := t.sink
	t.mu.Unlock()
	if sink != nil && event.WantsLiveEvents(sink) {
		frame := modelCallEvent(trace)
		if t.window != nil {
			frame.ContextWindow = t.window()
		}
		sink.Emit(frame)
	}
}

// onUserMessage starts a new turn for the rows that follow. Turns are counted by
// the user's messages, and one can come in the middle of a run.
func (t *trajectoryTrace) onUserMessage() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.turn, t.step, t.agentSteps = 0, 0, nil
}

// onAssistantMessage consumes the pending trace of the assistant message just
// stored and writes its llm_calls row. It is best-effort: a store failure never
// changes the turn.
func (t *trajectoryTrace) onAssistantMessage(ctx context.Context) {
	if t == nil {
		return
	}
	t.mu.Lock()
	trace := t.pending
	t.pending = nil
	t.mu.Unlock()
	if trace == nil {
		return
	}
	if err := t.record(ctx, *trace); err != nil {
		_ = err
	}
}

// record assigns turn/step and persists one row.
func (t *trajectoryTrace) record(ctx context.Context, trace llm.CallTrace) error {
	t.mu.Lock()
	if t.turn == 0 {
		t.turn = t.countTurnLocked(ctx)
	}
	t.step++
	turn, step := t.turn, t.step
	t.mu.Unlock()
	row := llmCallRow(turn, step, trace)
	if t.shared != nil {
		row.SharedTokens = t.shared()
	}
	return t.store(ctx, row)
}

// onAgentCall stores one completed model call of a scout (v0.9.0): the lead's
// turn, a step counted per agent, and the agent column set. The scout sink
// already sent its model_call frame, so none is sent here. Best-effort.
func (t *trajectoryTrace) onAgentCall(ctx context.Context, agent string, trace llm.CallTrace) {
	if t == nil || agent == "" {
		return
	}
	t.mu.Lock()
	if t.turn == 0 {
		t.turn = t.countTurnLocked(ctx)
	}
	if t.agentSteps == nil {
		t.agentSteps = map[string]int{}
	}
	t.agentSteps[agent]++
	turn, step := t.turn, t.agentSteps[agent]
	t.mu.Unlock()
	row := llmCallRow(turn, step, trace)
	row.Agent = agent
	_ = t.store(ctx, row)
}

// agentCallTrace returns the scouts' call recorder of the running turn, or nil
// when no recorder is armed.
func (r *Runner) agentCallTrace(ctx context.Context) func(string, llm.CallTrace) {
	if r == nil {
		return nil
	}
	trace := r.trace.Load()
	if trace == nil {
		return nil
	}
	return func(agent string, call llm.CallTrace) { trace.onAgentCall(ctx, agent, call) }
}

// llmCallRow is the stored row of one call at turn/step.
func llmCallRow(turn, step int, trace llm.CallTrace) store.LLMCall {
	row := store.LLMCall{
		Turn:          turn,
		Step:          step,
		Model:         trace.Model,
		StartedAt:     trace.StartedAt,
		DurationMS:    int64(trace.Duration / time.Millisecond),
		ReasoningText: redact.String(trace.ReasoningText),
	}
	if trace.HaveFirst {
		ms := int64(trace.FirstToken / time.Millisecond)
		row.FirstTokenMS = &ms
	}
	if trace.HaveGeneration {
		ms := int64(trace.Generation / time.Millisecond)
		row.GenerationMS = &ms
	}
	if trace.Usage.PromptTokens > 0 {
		n := trace.Usage.PromptTokens
		row.PromptTokens = &n
	}
	if trace.Usage.CompletionTokens > 0 {
		n := trace.Usage.CompletionTokens
		row.CompletionTokens = &n
	}
	if trace.Usage.ReasoningTokens > 0 {
		n := trace.Usage.ReasoningTokens
		row.ReasoningTokens = &n
	}
	if trace.Usage.CachedReported {
		n := trace.Usage.CachedTokens
		row.CachedTokens = &n
	}
	if blocks := toolCallBlocks(trace.ToolCalls); len(blocks) > 0 {
		if raw, err := json.Marshal(blocks); err == nil {
			row.ToolCalls = raw
		}
	}
	if spans := rateLimitSpans(trace.RateLimits); len(spans) > 0 {
		if raw, err := json.Marshal(spans); err == nil {
			row.RateLimits = raw
		}
	}
	return row
}

// store persists one row; no session service stores nothing.
func (t *trajectoryTrace) store(ctx context.Context, row store.LLMCall) error {
	svc := t.mem.Service()
	if svc == nil {
		return nil
	}
	ictx, cancel := t.mem.Isolated(ctx)
	defer cancel()
	_, err := svc.RecordLLMCall(ictx, t.sessionID, row)
	return err
}

// countTurnLocked reads the stored messages and counts the user messages: the
// current turn's user message is already stored when the first model call of
// the turn completes.
func (t *trajectoryTrace) countTurnLocked(ctx context.Context) int {
	svc := t.mem.Service()
	if svc == nil {
		return 1
	}
	msgs, err := svc.LoadMessages(ctx, t.sessionID)
	if err != nil {
		return 1
	}
	count := 0
	for _, m := range msgs {
		if m.Role == "user" {
			count++
		}
	}
	if count == 0 {
		return 1
	}
	return count
}

// modelCallEvent is the live SSE frame of one completed model call.
func modelCallEvent(trace llm.CallTrace) event.ModelCall {
	out := event.ModelCall{
		Model:      trace.Model,
		StartedAt:  trace.StartedAt.UTC().Format(time.RFC3339),
		DurationMS: int64(trace.Duration / time.Millisecond),
		Reasoning:  redact.String(trace.ReasoningText),
		ToolCalls:  toolCallBlocks(trace.ToolCalls),
	}
	if trace.HaveFirst {
		ms := int64(trace.FirstToken / time.Millisecond)
		out.FirstTokenMS = &ms
	}
	if trace.HaveGeneration {
		ms := int64(trace.Generation / time.Millisecond)
		out.GenerationMS = &ms
	}
	if trace.Usage.PromptTokens > 0 {
		n := trace.Usage.PromptTokens
		out.PromptTokens = &n
	}
	if trace.Usage.CompletionTokens > 0 {
		n := trace.Usage.CompletionTokens
		out.CompletionTokens = &n
	}
	if trace.Usage.ReasoningTokens > 0 {
		n := trace.Usage.ReasoningTokens
		out.ReasoningTokens = &n
	}
	if trace.Usage.CachedReported {
		n := trace.Usage.CachedTokens
		out.CachedTokens = &n
	}
	out.RateLimits = rateLimitSpans(trace.RateLimits)
	return out
}

// rateLimitSpans converts the call's 429 waits to the frame and row shape; nil
// when the call had none.
func rateLimitSpans(waits []llm.RateLimitWait) []event.RateLimitSpan {
	if len(waits) == 0 {
		return nil
	}
	out := make([]event.RateLimitSpan, 0, len(waits))
	for _, w := range waits {
		out = append(out, event.RateLimitSpan{Attempt: w.Attempt, RetryAfterS: w.RetryAfterS, WaitedMS: w.WaitedMS})
	}
	return out
}

// toolCallBlocks converts the provider-returned calls to the page block shape.
// The arguments are masked here, once, so the live frame and the stored
// llm_calls row never carry a secret the model put in a call.
func toolCallBlocks(calls []llm.ToolCall) []event.ToolCallBlock {
	out := make([]event.ToolCallBlock, 0, len(calls))
	for _, c := range calls {
		out = append(out, event.ToolCallBlock{ID: c.ID, Name: c.Function.Name, Arguments: redact.Arguments(c.Function.Arguments)})
	}
	return out
}
