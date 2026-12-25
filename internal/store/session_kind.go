package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// ErrNotChat is a session that has a folder already.
var ErrNotChat = errors.New("store: the session is not a chat")

// OpenInFolder makes a chat a code session in cwd, with all it has. What recall
// keeps of it moves to the project too.
func (s *Store) OpenInFolder(ctx context.Context, profile, id, cwd string, projectID *int64) error {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var kind string
		err := tx.QueryRow(ctx, `
			SELECT kind FROM sessions WHERE id = $1::uuid AND profile = $2 FOR UPDATE`, id, profile).Scan(&kind)
		switch {
		case errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err):
			return ErrSessionNotFound
		case err != nil:
			return err
		case kind != KindChat:
			return ErrNotChat
		}
		if _, err := tx.Exec(ctx, `
			UPDATE sessions SET kind = 'code', cwd = $2, project_id = $3 WHERE id = $1::uuid`, id, cwd, projectID); err != nil {
			return err
		}
		if projectID == nil {
			return nil
		}
		return moveSessionChunks(ctx, tx, id, *projectID)
	})
	if err != nil {
		return fmt.Errorf("store: open in folder: %w", err)
	}
	return nil
}

// moveSessionChunks gives the recall copies of a session to a project. The
// project keeps its own copy of a text that both have.
func moveSessionChunks(ctx context.Context, tx pgx.Tx, id string, projectID int64) error {
	if ok, err := chunksExist(ctx, tx); err != nil || !ok {
		return err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM memory_chunks c
		WHERE c.source IN ('turn', 'summary') AND c.ref->>'session_id' = $1 AND c.project_id IS NULL
		  AND EXISTS (SELECT 1 FROM memory_chunks o WHERE o.project_id = $2 AND o.profile = c.profile
		              AND o.source = c.source AND o.content_hash = c.content_hash)`, id, projectID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE memory_chunks SET project_id = $2
		WHERE source IN ('turn', 'summary') AND ref->>'session_id' = $1 AND project_id IS NULL`, id, projectID)
	return err
}
