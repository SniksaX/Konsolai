package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// chunksExist reports whether this schema has the RAG table: a database
// without pgvector never creates it.
func chunksExist(ctx context.Context, tx pgx.Tx) (bool, error) {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('memory_chunks') IS NOT NULL`).Scan(&ok); err != nil {
		return false, fmt.Errorf("store: find chunk table: %w", err)
	}
	return ok, nil
}

// deleteSessionChunks removes the recall copies of the given sessions. The
// session id of a turn or summary chunk is in its ref.
func deleteSessionChunks(ctx context.Context, tx pgx.Tx, ids []string) error {
	if ok, err := chunksExist(ctx, tx); err != nil || !ok {
		return err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM memory_chunks
		WHERE source IN ('turn', 'summary') AND ref->>'session_id' = ANY($1::text[])`, ids); err != nil {
		return fmt.Errorf("store: delete session chunks: %w", err)
	}
	return nil
}

// pruneChunks removes the chunks whose session is gone and the web pages older
// than the retention. A chunk without a session id is kept.
func pruneChunks(ctx context.Context, tx pgx.Tx, retentionDays int) error {
	if ok, err := chunksExist(ctx, tx); err != nil || !ok {
		return err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM memory_chunks c
		WHERE c.source IN ('turn', 'summary') AND c.ref->>'session_id' <> ''
		  AND NOT EXISTS (SELECT 1 FROM sessions s WHERE s.id::text = c.ref->>'session_id')`); err != nil {
		return fmt.Errorf("store: prune session chunks: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM memory_chunks
		WHERE source = 'web' AND created_at < now() - make_interval(days => $1)`, retentionDays); err != nil {
		return fmt.Errorf("store: prune web chunks: %w", err)
	}
	return nil
}
