package session

import (
	"context"

	"github.com/SniksaX/Konsolai/internal/store"
)

// memoryLLMCallCap bounds the stored model calls per in-memory session, like
// the message cap. The oldest call is evicted first; the sequence stays
// monotonic so a caller can still order the rows it reads.
const memoryLLMCallCap = 512

// RecordLLMCall appends one model call for an in-memory session.
func (m *Memory) RecordLLMCall(_ context.Context, sessionID string, call store.LLMCall) (int, error) {
	call.ReasoningText = clipText(call.ReasoningText, maxTextBytes)
	call.ToolCalls, call.RateLimits = ownJSON(call.ToolCalls), ownJSON(call.RateLimits)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return 0, err
	}
	if _, ok := m.sessions[sessionID]; !ok {
		return 0, errNoSession
	}
	calls := m.llmCalls[sessionID]
	seq := 1
	if len(calls) > 0 {
		seq = calls[len(calls)-1].Seq + 1
	}
	call.Seq = seq
	calls = append(calls, call)
	if len(calls) > memoryLLMCallCap {
		calls = append([]store.LLMCall(nil), calls[len(calls)-memoryLLMCallCap:]...)
	}
	m.llmCalls[sessionID] = calls
	m.settle(sessionID, false)
	return seq, nil
}

// ListLLMCalls returns the stored model calls of one in-memory session in call
// order. The returned slice is detached from the backend.
func (m *Memory) ListLLMCalls(_ context.Context, sessionID string) ([]store.LLMCall, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, err
	}
	if _, ok := m.sessions[sessionID]; !ok {
		return nil, errNoSession
	}
	calls := m.llmCalls[sessionID]
	out := make([]store.LLMCall, len(calls))
	copy(out, calls)
	return out, nil
}
