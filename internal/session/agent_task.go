package session

import (
	"context"

	"github.com/SniksaX/Konsolai/internal/store"
)

// UpdateAgentTask updates one in-memory task's scheduler status (group 4).
func (m *Memory) UpdateAgentTask(_ context.Context, sessionID string, task store.AgentTask) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	if _, ok := m.sessions[sessionID]; !ok {
		return errNoSession
	}
	tasks := m.agentTasks[sessionID]
	for i := range tasks {
		if tasks[i].Turn == task.Turn && tasks[i].Key == task.Key {
			tasks[i].Status = task.Status
			tasks[i].AgentRunID = task.AgentRunID
			return nil
		}
	}
	return nil
}

// RecordAgentTask records one task for an in-memory session.
func (m *Memory) RecordAgentTask(_ context.Context, sessionID string, task store.AgentTask) (int64, error) {
	task = store.MaskAgentTask(task)
	task.Title, task.Brief = clipText(task.Title, maxTextBytes), clipText(task.Brief, maxTextBytes)
	task.Acceptance = clipText(task.Acceptance, maxTextBytes)
	task.Targets, task.DependsOn = ownJSON(task.Targets), ownJSON(task.DependsOn)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return 0, err
	}
	if _, ok := m.sessions[sessionID]; !ok {
		return 0, errNoSession
	}
	tasks := m.agentTasks[sessionID]
	next := int64(1)
	if len(tasks) > 0 {
		next = tasks[len(tasks)-1].ID + 1
	}
	task.ID = next
	tasks = append(tasks, task)
	m.agentTasks[sessionID] = newest(tasks, maxAgentTasksPerSession)
	m.settle(sessionID, false)
	return next, nil
}

// ListAgentTasks returns the memory session's tasks in insert order.
func (m *Memory) ListAgentTasks(_ context.Context, sessionID string) ([]store.AgentTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, err
	}
	if _, ok := m.sessions[sessionID]; !ok {
		return nil, errNoSession
	}
	out := append([]store.AgentTask(nil), m.agentTasks[sessionID]...)
	return out, nil
}

// Postgres task methods delegate to the store (optional capability; adding
// them does not change the Service interface).
func (p *Postgres) RecordAgentTask(ctx context.Context, sessionID string, task store.AgentTask) (int64, error) {
	s, err := p.store()
	if err != nil {
		return 0, err
	}
	return s.RecordAgentTask(ctx, sessionID, task)
}

func (p *Postgres) UpdateAgentTask(ctx context.Context, sessionID string, task store.AgentTask) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.UpdateAgentTask(ctx, sessionID, task)
}

func (p *Postgres) ListAgentTasks(ctx context.Context, sessionID string) ([]store.AgentTask, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.ListAgentTasks(ctx, sessionID)
}
