package session

import (
	"context"

	"github.com/SniksaX/Konsolai/internal/store"
)

// memoryAgentRunCap bounds the stored scout runs per in-memory session, like
// the model call cap. The oldest run is evicted first.
const memoryAgentRunCap = 256

// RecordAgentRun delegates to the store's additive agent_runs table (v0.8).
func (p *Postgres) RecordAgentRun(ctx context.Context, sessionID string, run store.AgentRun) (int64, error) {
	s, err := p.store()
	if err != nil {
		return 0, err
	}
	return s.RecordAgentRun(ctx, sessionID, run)
}

// ListAgentRuns delegates to the store's additive agent_runs table (v0.8).
func (p *Postgres) ListAgentRuns(ctx context.Context, sessionID string) ([]store.AgentRun, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.ListAgentRuns(ctx, sessionID)
}

// RecordAgentRun appends one scout run for an in-memory session. The memory
// backend keeps no action rows, so the run keeps its tool call id and no
// parent action id.
func (m *Memory) RecordAgentRun(_ context.Context, sessionID string, run store.AgentRun) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return 0, err
	}
	if _, ok := m.sessions[sessionID]; !ok {
		return 0, errNoSession
	}
	runs := m.agentRuns[sessionID]
	id := int64(1)
	if len(runs) > 0 {
		id = runs[len(runs)-1].ID + 1
	}
	run.ID, run.ParentActionID = id, nil
	run.Transcript = append([]byte(nil), run.Transcript...)
	runs = append(runs, run)
	if len(runs) > memoryAgentRunCap {
		runs = append([]store.AgentRun(nil), runs[len(runs)-memoryAgentRunCap:]...)
	}
	m.agentRuns[sessionID] = runs
	return id, nil
}

// ListAgentRuns returns the stored scout runs of one in-memory session in
// insert order. The returned slice is detached from the backend.
func (m *Memory) ListAgentRuns(_ context.Context, sessionID string) ([]store.AgentRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, err
	}
	if _, ok := m.sessions[sessionID]; !ok {
		return nil, errNoSession
	}
	runs := m.agentRuns[sessionID]
	out := make([]store.AgentRun, len(runs))
	copy(out, runs)
	return out, nil
}
