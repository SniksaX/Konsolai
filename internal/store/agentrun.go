package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/SniksaX/Konsolai/internal/redact"
)

// AgentRun is one stored read-only scout (v0.8) behind a parent "scout" tool
// call. Rows live only in agent_runs: they never reach messages, actions,
// turn stats or file changes, so history, resume and /undo never see them.
type AgentRun struct {
	ID   int64
	Turn int
	// ParentActionID is the parent's "scout" action; nil when that action was
	// not stored.
	ParentActionID *int64
	// ToolCallID is the parent's tool call id. On insert it resolves
	// ParentActionID; on read it comes back from the parent action.
	ToolCallID string
	Agent      string
	// Name and Effort are the agent's readable name and effort preset
	// (v0.9.0, migration 0021); "" stores NULL.
	Name      string
	Effort    string
	Task      string
	Status    string
	Model     string
	TokensIn  int
	TokensOut int
	StartedAt time.Time
	EndedAt   *time.Time
	Summary   string
	Error     string
	// Transcript is the scout's masked message history encoded as JSON.
	Transcript []byte
}

// RecordAgentRun stores one scout run. The parent action is the newest action
// of the session with the run's tool call id; the caller treats a failure as
// best-effort.
func (s *Store) RecordAgentRun(ctx context.Context, sessionID string, run AgentRun) (int64, error) {
	if s == nil || s.pool == nil {
		return 0, fmt.Errorf("store: record agent run: no pool")
	}
	if sessionID == "" {
		return 0, fmt.Errorf("store: record agent run: empty session")
	}
	// The task, summary and error are masked here whatever the caller passed,
	// like a message or an action, before the query timeout starts.
	run.Task = redact.String(run.Task)
	run.Summary = redact.String(run.Summary)
	run.Error = redact.String(run.Error)
	run.Name = redact.String(run.Name)
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	if model := run.Model; len(model) > 200 {
		run.Model = model[:200]
	}
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO agent_runs (
			session_id, turn_id, parent_action_id, agent, task, status, model,
			tokens_in, tokens_out, started_at, ended_at, summary, error, transcript, name, effort
		) VALUES (
			$1::uuid, $2,
			(SELECT id FROM actions WHERE session_id = $1::uuid AND tool_call_id = $3 AND $3 <> ''
				ORDER BY id DESC LIMIT 1),
			$4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14::jsonb, NULLIF($15, ''), NULLIF($16, ''))
		RETURNING id`,
		sessionID, run.Turn, run.ToolCallID, run.Agent, run.Task, run.Status, run.Model,
		run.TokensIn, run.TokensOut, run.StartedAt, run.EndedAt, run.Summary, run.Error,
		nullableJSON(run.Transcript), run.Name, run.Effort).Scan(&id)
	if err != nil {
		storeWriteError("agent_runs", "insert", err)
		return 0, fmt.Errorf("store: record agent run: %w", err)
	}
	return id, nil
}

// ListAgentRuns returns every stored scout run of one session in turn and
// insert order, each with its parent's tool call id.
func (s *Store) ListAgentRuns(ctx context.Context, sessionID string) ([]AgentRun, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("store: list agent runs: no pool")
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT r.id, r.turn_id, r.parent_action_id, COALESCE(a.tool_call_id, ''),
			r.agent, r.task, r.status, r.model, r.tokens_in, r.tokens_out,
			r.started_at, r.ended_at, r.summary, r.error, r.transcript,
			COALESCE(r.name, ''), COALESCE(r.effort, '')
		FROM agent_runs r LEFT JOIN actions a ON a.id = r.parent_action_id
		WHERE r.session_id = $1::uuid ORDER BY r.turn_id, r.id`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: list agent runs: %w", err)
	}
	defer rows.Close()
	var out []AgentRun
	for rows.Next() {
		var r AgentRun
		if err := rows.Scan(&r.ID, &r.Turn, &r.ParentActionID, &r.ToolCallID,
			&r.Agent, &r.Task, &r.Status, &r.Model, &r.TokensIn, &r.TokensOut,
			&r.StartedAt, &r.EndedAt, &r.Summary, &r.Error, &r.Transcript, &r.Name, &r.Effort); err != nil {
			return nil, fmt.Errorf("store: scan agent run: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list agent runs: %w", err)
	}
	return out, nil
}

// deleteAgentRunsFromTurn removes the scout runs of the last (re-run) turn and
// every later one; it runs inside DeleteRegenerateTail's transaction.
func deleteAgentRunsFromTurn(ctx context.Context, tx pgx.Tx, sessionID string, fromTurn int) error {
	if _, err := tx.Exec(ctx, `DELETE FROM agent_runs WHERE session_id = $1::uuid AND turn_id >= $2`, sessionID, fromTurn); err != nil {
		return fmt.Errorf("store: regenerate tail: agent runs: %w", err)
	}
	return nil
}

// UpdateAgentRunTranscript replaces the stored transcript (and the additive
// follow-up facts) of one scout run: the agent chat's resumed conversation
// writes back to the same agent_runs row, so a reload shows the whole
// transcript. The newest row for the session/turn/agent is updated; an unknown
// row is a no-op (the caller treats a missing run as a gap, never an error).
func (s *Store) UpdateAgentRunTranscript(ctx context.Context, sessionID string, turn int, agent string, run AgentRun) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("store: update agent run: no pool")
	}
	if sessionID == "" {
		return fmt.Errorf("store: update agent run: empty session")
	}
	run.Summary = redact.String(run.Summary)
	run.Error = redact.String(run.Error)
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	tag, err := s.pool.Exec(ctx, `
		UPDATE agent_runs SET
			transcript = $4::jsonb,
			tokens_in = $5, tokens_out = $6,
			status = $7, summary = $8, error = $9,
			ended_at = COALESCE($10, ended_at),
			model = CASE WHEN $11 <> '' THEN $11 ELSE model END,
			effort = COALESCE(NULLIF($12, ''), effort)
		WHERE id = (
			SELECT id FROM agent_runs
			WHERE session_id = $1::uuid AND turn_id = $2 AND agent = $3
			ORDER BY id DESC LIMIT 1
		)`,
		sessionID, turn, agent, nullableJSON(run.Transcript),
		run.TokensIn, run.TokensOut, run.Status, run.Summary, run.Error, run.EndedAt, run.Model, run.Effort)
	if err != nil {
		storeWriteError("agent_runs", "update", err)
		return fmt.Errorf("store: update agent run: %w", err)
	}
	_ = tag
	return nil
}
