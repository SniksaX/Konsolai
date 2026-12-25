package scout

import (
	"context"
	"errors"
	"strings"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// The agent chat (group 3e): the page sends one follow-up message to a scout of
// the running turn. A running scout queues it and delivers it at the next step
// boundary; a finished scout is resumed from its stored transcript with the new
// message, under the same read-only tools, model, effort and remaining token
// budget, and its frames keep the agent id.
var (
	// ErrEmptyMessage is a follow-up with no text.
	ErrEmptyMessage = errors.New("message is empty")
	// ErrBudgetExhausted is a follow-up to an agent whose token budget is spent.
	ErrBudgetExhausted = errors.New("agent budget exhausted")
	// ErrTurnEnded is a follow-up after the turn's scouts were closed.
	ErrTurnEnded = errors.New("turn ended")
)

// SetContext gives the turn the parent context: a resumed conversation stops
// with it.
func (t *Turn) SetContext(ctx context.Context) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.ctx = ctx
	t.mu.Unlock()
}

// SetResumeCallback makes the turn report one resumed conversation when it
// finishes, so the runner persists its transcript back to agent_runs.
func (t *Turn) SetResumeCallback(cb func(Result)) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.onResume = cb
	t.mu.Unlock()
}

// Send queues one follow-up message for a running agent, or resumes one that
// already finished. It is safe for concurrent callers; the queue is drained at
// the agent loop's next step boundary.
func (t *Turn) Send(id, text string) error {
	if t == nil {
		return ErrTurnEnded
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return ErrEmptyMessage
	}
	t.mu.Lock()
	if t.inbox == nil {
		t.inbox = map[string][]string{}
	}
	if _, running := t.running[id]; running {
		t.inbox[id] = append(t.inbox[id], text)
		t.mu.Unlock()
		return nil
	}
	prev, ok := t.finishedByIDLocked(id)
	ctx := t.ctx
	t.mu.Unlock()
	if !ok {
		return ErrNoAgent
	}
	if budget := t.base.Budget; budget > 0 && prev.TokensIn+prev.TokensOut >= budget {
		return ErrBudgetExhausted
	}
	t.resume(ctx, prev, text)
	return nil
}

// drainInboxLocked returns and forgets the queued messages of one agent.
func (t *Turn) drainInboxLocked(id string) []string {
	queued := t.inbox[id]
	if len(queued) == 0 {
		return nil
	}
	delete(t.inbox, id)
	return queued
}

// Inbox returns the poller of one agent's queue, for the agent loop.
func (t *Turn) inboxPoller(id string) func() []string {
	return func() []string {
		t.mu.Lock()
		defer t.mu.Unlock()
		return t.drainInboxLocked(id)
	}
}

// finishedByIDLocked finds the newest finished result of one agent.
func (t *Turn) finishedByIDLocked(id string) (Result, bool) {
	for i := len(t.done) - 1; i >= 0; i-- {
		if t.done[i].ID == id {
			return t.done[i], true
		}
	}
	return Result{}, false
}

// resume starts the continuation of one finished agent from its transcript.
func (t *Turn) resume(ctx context.Context, prev Result, text string) {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg := t.base
	cfg.ID = prev.ID
	cfg.CallID = prev.CallID
	cfg.Task = text
	cfg.History = append([]llm.Message(nil), prev.Transcript...)
	cfg.Effort = prev.Effort
	cfg.Model = prev.Model
	cfg.Names = t.names
	cfg.Inbox = t.inboxPoller(prev.ID)
	if budget := t.base.Budget; budget > 0 {
		used := prev.TokensIn + prev.TokensOut
		cfg.Budget = budget - used
	}
	childCtx, cancel := context.WithCancel(ctx)
	t.begin(prev.ID, cancel, Result{ID: prev.ID, CallID: prev.CallID, Task: redactTask(text), Model: prev.Model, Effort: prev.Effort})
	go func() {
		defer cancel()
		res := t.runContinuation(childCtx, cfg)
		// The continuation's transcript is the stored one plus the new turns.
		res.Transcript = append(append([]llm.Message(nil), prev.Transcript...), res.Transcript...)
		res.StartedAt = prev.StartedAt
		res.TokensIn += prev.TokensIn
		res.TokensOut += prev.TokensOut
		res.CallID = prev.CallID
		t.end(res)
		t.mu.Lock()
		cb := t.onResume
		t.mu.Unlock()
		if cb != nil {
			cb(res)
		}
	}()
}

// runContinuation builds a client for the resumed scout and runs it once.
func (t *Turn) runContinuation(ctx context.Context, cfg Config) Result {
	client, err := t.newClient()
	if err != nil || client == nil {
		msg := "sub-agent: no model client"
		if err != nil {
			msg = "sub-agent: " + err.Error()
		}
		return Result{ID: cfg.ID, CallID: cfg.CallID, Task: redactTask(cfg.Task), Model: cfg.Model, Effort: cfg.Effort,
			Status: event.AgentFailed, Err: msg}
	}
	cfg.Client = client
	// The resumed run is marked as inside a scout on its context (the scout
	// registry has no scout tool anyway); cfg.Depth stays the parent's depth,
	// so the ordinary MaxDepth guard does not reject the continuation.
	return Run(withDepth(ctx, MaxDepth), cfg)
}

// redactTask is the display form of the queued message.
func redactTask(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > 400 {
		text = strings.TrimSpace(text[:400]) + "…"
	}
	return text
}

// Close stops the resumed conversations of the turn (the ordinary scouts are
// stopped by their own call context).
func (t *Turn) Close() {
	if t == nil {
		return
	}
	t.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(t.cancels))
	for id, cancel := range t.cancels {
		cancels = append(cancels, cancel)
		delete(t.cancels, id)
	}
	t.ctx = nil
	t.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// RunningIDs lists the ids of the scouts running now (tests and diagnostics).
func (t *Turn) RunningIDs() []string {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, 0, len(t.running))
	for id := range t.running {
		out = append(out, id)
	}
	return out
}
