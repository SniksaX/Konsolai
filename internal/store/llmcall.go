package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// LLMCall is one stored model call: the data behind the deeper trajectory
// (F9). Unknown values are nil pointers so the schema never invents a number.
// ToolCalls is the provider-returned tool-call blocks encoded as JSON
// (id/name/arguments), exactly as the model returned them.
type LLMCall struct {
	Seq              int
	Turn             int
	Step             int
	Model            string
	StartedAt        time.Time
	DurationMS       int64
	FirstTokenMS     *int64
	GenerationMS     *int64
	PromptTokens     *int
	CompletionTokens *int
	ReasoningTokens  *int
	ReasoningText    string
	ToolCalls        []byte
	// RateLimits is the call's 429 waits encoded as JSON
	// ([{attempt, retry_after_s, waited_ms}]); nil when there was none or the
	// row was stored before migration 0019.
	RateLimits []byte
	// CachedTokens is the prompt tokens the provider served from its cache
	// (v0.8.3); nil when the provider did not say or the row predates
	// migration 0020.
	CachedTokens *int
	// Agent is the scout id of an agent's call (v0.9.0, migration 0021); ""
	// is the lead and stores NULL.
	Agent string
	// SharedTokens is the part of PromptTokens that the shared files of the
	// project took, estimated; nil is none (migration 0025).
	SharedTokens *int
}

// RecordLLMCall appends one model call for a session. Seq is assigned
// per session (1-based call order) under an advisory lock, so concurrent
// writers cannot collide; the caller treats a failure as best-effort.
func (s *Store) RecordLLMCall(ctx context.Context, sessionID string, call LLMCall) (int, error) {
	if s == nil || s.pool == nil {
		return 0, fmt.Errorf("store: record llm call: no pool")
	}
	if sessionID == "" {
		return 0, fmt.Errorf("store: record llm call: empty session")
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		storeWriteError("llm_calls", "insert", err)
		return 0, fmt.Errorf("store: record llm call: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "llm_calls:"+sessionID); err != nil {
		return 0, fmt.Errorf("store: record llm call: lock: %w", err)
	}
	var seq int
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(seq), 0) + 1 FROM llm_calls WHERE session_id = $1::uuid`,
		sessionID).Scan(&seq); err != nil {
		return 0, fmt.Errorf("store: record llm call: seq: %w", err)
	}
	if model := call.Model; len(model) > 200 {
		call.Model = model[:200]
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO llm_calls (
			session_id, seq, turn, step, model, started_at, duration_ms,
			first_token_ms, generation_ms, prompt_tokens, completion_tokens,
			reasoning_tokens, reasoning_text, tool_calls, rate_limits, cached_tokens, agent, shared_tokens
		) VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14::jsonb, $15::jsonb, $16, NULLIF($17, ''), $18)`,
		sessionID, seq, call.Turn, call.Step, call.Model, call.StartedAt, call.DurationMS,
		call.FirstTokenMS, call.GenerationMS, call.PromptTokens, call.CompletionTokens,
		call.ReasoningTokens, call.ReasoningText, nullableJSON(call.ToolCalls), nullableJSON(call.RateLimits), call.CachedTokens, call.Agent, call.SharedTokens)
	if err != nil {
		storeWriteError("llm_calls", "insert", err)
		return 0, fmt.Errorf("store: record llm call: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		storeWriteError("llm_calls", "insert_commit", err)
		return 0, fmt.Errorf("store: record llm call: commit: %w", err)
	}
	return seq, nil
}

// ListLLMCalls returns every stored model call of one session in call order.
func (s *Store) ListLLMCalls(ctx context.Context, sessionID string) ([]LLMCall, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("store: list llm calls: no pool")
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT seq, turn, step, model, started_at, duration_ms,
			first_token_ms, generation_ms, prompt_tokens, completion_tokens,
			reasoning_tokens, reasoning_text, tool_calls, rate_limits, cached_tokens, COALESCE(agent, ''), shared_tokens
		FROM llm_calls WHERE session_id = $1::uuid ORDER BY seq`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: list llm calls: %w", err)
	}
	defer rows.Close()
	var out []LLMCall
	for rows.Next() {
		var c LLMCall
		if err := rows.Scan(&c.Seq, &c.Turn, &c.Step, &c.Model, &c.StartedAt, &c.DurationMS,
			&c.FirstTokenMS, &c.GenerationMS, &c.PromptTokens, &c.CompletionTokens,
			&c.ReasoningTokens, &c.ReasoningText, &c.ToolCalls, &c.RateLimits, &c.CachedTokens, &c.Agent, &c.SharedTokens); err != nil {
			return nil, fmt.Errorf("store: scan llm call: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list llm calls: %w", err)
	}
	return out, nil
}

// deleteLLMCallsFromTurn removes the calls of the last (re-run) turn and every
// later one; it runs inside DeleteRegenerateTail's transaction.
func deleteLLMCallsFromTurn(ctx context.Context, tx pgx.Tx, sessionID string, fromTurn int) (int64, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM llm_calls WHERE session_id = $1::uuid AND turn >= $2`, sessionID, fromTurn)
	if err != nil {
		return 0, fmt.Errorf("store: regenerate tail: llm calls: %w", err)
	}
	return tag.RowsAffected(), nil
}
