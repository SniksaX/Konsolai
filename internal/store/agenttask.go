package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/SniksaX/Konsolai/internal/redact"
)

// AgentTask is one task a lead hands to an agent (v0.9.0, migration 0021).
// Group 4 writes them; the store masks the free text on insert.
type AgentTask struct {
	ID    int64
	Turn  int
	Key   string
	Title string
	Brief string
	Owner string
	// Effort is the preset the task runs at (low, medium or max).
	Effort string
	// Targets and DependsOn are JSON arrays; nil stores NULL.
	Targets    []byte
	DependsOn  []byte
	Acceptance string
	Status     string
	// AgentRunID names the agent_runs row that worked the task; nil until one
	// did. No foreign key: the session cascade and the regenerate turn cleanup
	// remove the rows.
	AgentRunID *int64
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// RecordAgentTask stores one task. Title, brief and acceptance are masked
// here whatever the caller passed.
func (s *Store) RecordAgentTask(ctx context.Context, sessionID string, task AgentTask) (int64, error) {
	if s == nil || s.pool == nil {
		return 0, fmt.Errorf("store: record agent task: no pool")
	}
	if sessionID == "" {
		return 0, fmt.Errorf("store: record agent task: empty session")
	}
	task.Title = redact.String(task.Title)
	task.Brief = redact.String(task.Brief)
	task.Acceptance = redact.String(task.Acceptance)
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO agent_tasks (
			session_id, turn_id, task_key, title, brief, owner, effort,
			targets, depends_on, acceptance, status, agent_run_id
		) VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8::jsonb, $9::jsonb, $10, $11, $12)
		RETURNING id`,
		sessionID, task.Turn, task.Key, task.Title, task.Brief, task.Owner, task.Effort,
		nullableJSON(task.Targets), nullableJSON(task.DependsOn), task.Acceptance, task.Status, task.AgentRunID).Scan(&id)
	if err != nil {
		storeWriteError("agent_tasks", "insert", err)
		return 0, fmt.Errorf("store: record agent task: %w", err)
	}
	return id, nil
}

// ListAgentTasks returns every task of one session in turn and insert order.
func (s *Store) ListAgentTasks(ctx context.Context, sessionID string) ([]AgentTask, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("store: list agent tasks: no pool")
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT id, turn_id, task_key, title, brief, owner, effort, targets, depends_on,
			acceptance, status, agent_run_id, created_at, updated_at
		FROM agent_tasks WHERE session_id = $1::uuid ORDER BY turn_id, id`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: list agent tasks: %w", err)
	}
	defer rows.Close()
	var out []AgentTask
	for rows.Next() {
		var t AgentTask
		if err := rows.Scan(&t.ID, &t.Turn, &t.Key, &t.Title, &t.Brief, &t.Owner, &t.Effort, &t.Targets, &t.DependsOn,
			&t.Acceptance, &t.Status, &t.AgentRunID, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan agent task: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list agent tasks: %w", err)
	}
	return out, nil
}

// deleteAgentTasksFromTurn removes the tasks of the last (re-run) turn and
// every later one; it runs inside DeleteRegenerateTail's transaction.
func deleteAgentTasksFromTurn(ctx context.Context, tx pgx.Tx, sessionID string, fromTurn int) error {
	if _, err := tx.Exec(ctx, `DELETE FROM agent_tasks WHERE session_id = $1::uuid AND turn_id >= $2`, sessionID, fromTurn); err != nil {
		return fmt.Errorf("store: regenerate tail: agent tasks: %w", err)
	}
	return nil
}

// UpdateAgentTask updates the mutable scheduler fields of one task by its key
// (status, agent run id, updated_at). No schema change: the columns already
// exist in migration 0021. An unknown task is a no-op.
func (s *Store) UpdateAgentTask(ctx context.Context, sessionID string, task AgentTask) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("store: update agent task: no pool")
	}
	if sessionID == "" || task.Key == "" {
		return nil
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, `
		UPDATE agent_tasks SET status = $3, agent_run_id = $4, updated_at = now()
		WHERE session_id = $1::uuid AND task_key = $2 AND turn_id = $5`,
		sessionID, task.Key, task.Status, task.AgentRunID, task.Turn)
	if err != nil {
		storeWriteError("agent_tasks", "update", err)
		return fmt.Errorf("store: update agent task: %w", err)
	}
	return nil
}
