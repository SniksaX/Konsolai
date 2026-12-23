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

// memoryAgentRun masks a run like the store and bounds its texts.
func memoryAgentRun(run store.AgentRun) store.AgentRun {
	run = store.MaskAgentRun(run)
	run.Task, run.Summary = clipText(run.Task, maxTextBytes), clipText(run.Summary, maxTextBytes)
	run.Error, run.Transcript = clipText(run.Error, maxTextBytes), ownJSON(run.Transcript)
	return run
}

// RecordAgentRun appends one scout run for an in-memory session. In-memory
// actions have no row id, so the run keeps its tool call id and no parent
// action id.
func (m *Memory) RecordAgentRun(_ context.Context, sessionID string, run store.AgentRun) (int64, error) {
	run = memoryAgentRun(run)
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
	runs = append(runs, run)
	if len(runs) > memoryAgentRunCap {
		runs = append([]store.AgentRun(nil), runs[len(runs)-memoryAgentRunCap:]...)
	}
	m.agentRuns[sessionID] = runs
	m.settle(sessionID, false)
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

// UpdateAgentRunTranscript writes a resumed conversation's transcript back to
// the newest stored run of one scout (the agent chat, group 3e). It is an
// optional capability: callers type-assert it, so the Service interface and
// its fakes stay unchanged.
func (p *Postgres) UpdateAgentRunTranscript(ctx context.Context, sessionID string, turn int, agent string, run store.AgentRun) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.UpdateAgentRunTranscript(ctx, sessionID, turn, agent, run)
}

// UpdateAgentRunTranscript updates one in-memory scout run in place.
func (m *Memory) UpdateAgentRunTranscript(_ context.Context, sessionID string, turn int, agent string, run store.AgentRun) error {
	run = memoryAgentRun(run)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	runs := m.agentRuns[sessionID]
	index := -1
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].Turn == turn && runs[i].Agent == agent {
			index = i
			break
		}
	}
	if index < 0 {
		return nil
	}
	stored := runs[index]
	stored.Transcript = run.Transcript
	stored.TokensIn, stored.TokensOut = run.TokensIn, run.TokensOut
	stored.Status, stored.Summary, stored.Error = run.Status, run.Summary, run.Error
	if run.EndedAt != nil {
		stored.EndedAt = run.EndedAt
	}
	if run.Model != "" {
		stored.Model = run.Model
	}
	if run.Effort != "" {
		stored.Effort = run.Effort
	}
	runs[index] = stored
	if _, ok := m.sessions[sessionID]; ok {
		m.settle(sessionID, false)
	}
	return nil
}
