package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
)

// FlowTool names the action row that says how a turn went: the flow, the
// questions, the time and what became of the changes. No tool has this name.
const FlowTool = "turn_flow"

// ChoiceTool names the action row that holds what the user chose for a session
// in the message box. No tool has this name.
const ChoiceTool = "session_choice"

// QuestionTool names the action row that holds one question to the user: its
// kind, its words and the answer. No tool has this name, and no view shows it.
const QuestionTool = "question"

// SharedTool names the action row that says which shared files the model read in
// a turn, or that it was not allowed to. No tool has this name.
const SharedTool = "shared_files"

// StoppedMeta is the meta of a command that was running when its turn was
// stopped. It has no exit code.
const StoppedMeta = "stopped"

// WithoutFlow leaves out the rows that no tool wrote, for a view of what a turn
// did.
func WithoutFlow(rows []ActionRow) []ActionRow {
	return slices.DeleteFunc(slices.Clone(rows), func(r ActionRow) bool {
		return r.Tool == FlowTool || r.Tool == ChoiceTool || r.Tool == QuestionTool || r.Tool == SharedTool
	})
}

// LastArgs returns the arguments of the newest action row of one tool, nil when
// the session has none.
func (s *Store) LastArgs(ctx context.Context, sessionID, tool string) (json.RawMessage, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	var args []byte
	err := s.pool.QueryRow(ctx, `
		SELECT args FROM actions WHERE session_id = $1::uuid AND tool = $2
		ORDER BY seq DESC LIMIT 1`, sessionID, tool).Scan(&args)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: last args: %w", err)
	}
	return args, nil
}
