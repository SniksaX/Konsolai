package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/SniksaX/Konsolai/internal/pictures"
)

// ErrNoLastUserMessage is the regenerate not-found sentinel: the session exists
// but has no user message to replay, so it cannot be regenerated. The page
// answers 404.
var ErrNoLastUserMessage = errors.New("store: session has no user message")

// RegeneratePoint is the stored point a regenerate reuses: the last user message
// (kept) and the still-applied file changes recorded after it (the files the
// replaced answer changed).
type RegeneratePoint struct {
	LastUserSeq  int
	LastUserText string
	// LastUserAttachments describes the pictures of that message.
	LastUserAttachments []pictures.Info
	FilesChanged        int
}

// RegenerateCounts is how many tail rows one regenerate deleted.
type RegenerateCounts struct {
	Messages    int64
	Actions     int64
	FileChanges int64
	TurnStats   int64
}

// RegeneratePoint reads the last stored user message of one session of profile
// and the number of file changes after it that have not been undone yet. An
// unknown (or another profile's) session returns ErrSessionNotFound; a session
// with no user message returns ErrNoLastUserMessage.
func (s *Store) RegeneratePoint(ctx context.Context, profile, id string) (RegeneratePoint, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	if err := s.regenerateSessionExists(ctx, profile, id); err != nil {
		return RegeneratePoint{}, err
	}
	var point RegeneratePoint
	err := s.pool.QueryRow(ctx, `
		SELECT seq, content, attachments FROM messages
		WHERE session_id = $1::uuid AND role = 'user'
		ORDER BY seq DESC LIMIT 1`, id).Scan(&point.LastUserSeq, &point.LastUserText, &point.LastUserAttachments)
	if errors.Is(err, pgx.ErrNoRows) {
		return RegeneratePoint{}, ErrNoLastUserMessage
	}
	if err != nil {
		return RegeneratePoint{}, fmt.Errorf("store: regenerate point: %w", err)
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM file_changes
		WHERE session_id = $1::uuid AND seq > $2 AND reverted_at IS NULL`,
		id, point.LastUserSeq).Scan(&point.FilesChanged); err != nil {
		return RegeneratePoint{}, fmt.Errorf("store: regenerate point files: %w", err)
	}
	return point, nil
}

// RegenerateFileChanges lists the still-applied file changes recorded after the
// session's last user message, newest first (the order the undo machinery
// reverts them). An unknown session returns ErrSessionNotFound; a session with
// no user message returns ErrNoLastUserMessage.
func (s *Store) RegenerateFileChanges(ctx context.Context, profile, id string) ([]FileChangeRow, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	if err := s.regenerateSessionExists(ctx, profile, id); err != nil {
		return nil, err
	}
	lastSeq, err := s.lastUserSeq(ctx, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT f.id, f.session_id::text, f.seq, f.path, f.existed_before, f.before_content,
		       COALESCE(f.before_hash, ''), f.after_hash, f.diff, COALESCE(f.undo_blocked, '')
		FROM file_changes f
		WHERE f.session_id = $1::uuid AND f.seq > $2 AND f.reverted_at IS NULL
		ORDER BY f.seq DESC`, id, lastSeq)
	if err != nil {
		return nil, fmt.Errorf("store: regenerate file changes: %w", err)
	}
	defer rows.Close()
	var out []FileChangeRow
	for rows.Next() {
		var r FileChangeRow
		if err := rows.Scan(&r.ID, &r.SessionID, &r.Seq, &r.Path, &r.ExistedBefore, &r.BeforeContent,
			&r.BeforeHash, &r.AfterHash, &r.Diff, &r.UndoBlocked); err != nil {
			return nil, fmt.Errorf("store: scan regenerate file change: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteRegenerateTail removes, in one transaction, every message, action, file
// change and turn_stats row recorded after the session's last user message. The
// last user row and everything before it stay, so the caller can replay it.
//
// turn_stats rows carry no seq: the rows of the replaced answer are the ones
// created at or after the last user message.
//
// The compact state is never clobbered incorrectly: a summary that covered the
// deleted tail (compacted_upto > the last user seq) is cleared with its bound,
// so the kept history is read in full instead of being hidden by a summary of
// deleted messages. A summary that only covers kept messages is left alone.
func (s *Store) DeleteRegenerateTail(ctx context.Context, profile, id string) (RegenerateCounts, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return RegenerateCounts{}, fmt.Errorf("store: regenerate tail: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var sessionID string
	err = tx.QueryRow(ctx, `
		SELECT id::text FROM sessions
		WHERE id = $1::uuid AND profile = $2
		FOR UPDATE`, id, profile).Scan(&sessionID)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return RegenerateCounts{}, ErrSessionNotFound
	}
	if err != nil {
		return RegenerateCounts{}, fmt.Errorf("store: regenerate tail: find: %w", err)
	}
	var lastSeq int
	var lastUserCreated time.Time
	var counts RegenerateCounts
	err = tx.QueryRow(ctx, `
		SELECT seq, created_at FROM messages
		WHERE session_id = $1::uuid AND role = 'user'
		ORDER BY seq DESC LIMIT 1`, sessionID).Scan(&lastSeq, &lastUserCreated)
	if errors.Is(err, pgx.ErrNoRows) {
		return RegenerateCounts{}, ErrNoLastUserMessage
	}
	if err != nil {
		return RegenerateCounts{}, fmt.Errorf("store: regenerate tail: last user: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE sessions SET compacted_upto = NULL, compact_summary = NULL
		WHERE id = $1::uuid AND compacted_upto IS NOT NULL AND compacted_upto > $2`,
		sessionID, lastSeq); err != nil {
		return RegenerateCounts{}, fmt.Errorf("store: regenerate tail: compact: %w", err)
	}

	tag, err := tx.Exec(ctx, `DELETE FROM messages WHERE session_id = $1::uuid AND seq > $2`, sessionID, lastSeq)
	if err != nil {
		return RegenerateCounts{}, fmt.Errorf("store: regenerate tail: messages: %w", err)
	}
	counts.Messages = tag.RowsAffected()

	tag, err = tx.Exec(ctx, `DELETE FROM actions WHERE session_id = $1::uuid AND seq > $2`, sessionID, lastSeq)
	if err != nil {
		return RegenerateCounts{}, fmt.Errorf("store: regenerate tail: actions: %w", err)
	}
	counts.Actions = tag.RowsAffected()

	tag, err = tx.Exec(ctx, `DELETE FROM file_changes WHERE session_id = $1::uuid AND seq > $2`, sessionID, lastSeq)
	if err != nil {
		return RegenerateCounts{}, fmt.Errorf("store: regenerate tail: file changes: %w", err)
	}
	counts.FileChanges = tag.RowsAffected()

	tag, err = tx.Exec(ctx, `DELETE FROM turn_stats WHERE session_id = $1::uuid AND created_at >= $2`, sessionID, lastUserCreated)
	if err != nil {
		return RegenerateCounts{}, fmt.Errorf("store: regenerate tail: turn stats: %w", err)
	}
	counts.TurnStats = tag.RowsAffected()

	// The deeper trajectory (F9) rows of the re-run turn go with the messages
	// they describe; the turn number is the count of stored user messages, the
	// same rule the recorder uses.
	var lastTurn int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM messages WHERE session_id = $1::uuid AND role = 'user'`, sessionID).Scan(&lastTurn); err != nil {
		return RegenerateCounts{}, fmt.Errorf("store: regenerate tail: last turn: %w", err)
	}
	if _, err := deleteLLMCallsFromTurn(ctx, tx, sessionID, lastTurn); err != nil {
		return RegenerateCounts{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM team_runs WHERE session_id = $1::uuid AND turn_id >= $2`, sessionID, lastTurn); err != nil {
		return RegenerateCounts{}, fmt.Errorf("store: regenerate tail: team runs: %w", err)
	}
	if err := deleteAgentRunsFromTurn(ctx, tx, sessionID, lastTurn); err != nil {
		return RegenerateCounts{}, err
	}
	if err := deleteAgentTasksFromTurn(ctx, tx, sessionID, lastTurn); err != nil {
		return RegenerateCounts{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return RegenerateCounts{}, fmt.Errorf("store: regenerate tail: commit: %w", err)
	}
	return counts, nil
}

// regenerateSessionExists reports ErrSessionNotFound for an unknown, malformed
// or another profile's session id.
func (s *Store) regenerateSessionExists(ctx context.Context, profile, id string) error {
	var exists int
	err := s.pool.QueryRow(ctx, `SELECT 1 FROM sessions WHERE id = $1::uuid AND profile = $2`, id, profile).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return ErrSessionNotFound
	}
	if err != nil {
		return fmt.Errorf("store: regenerate session: %w", err)
	}
	return nil
}

// lastUserSeq reads the seq of the session's last user message.
func (s *Store) lastUserSeq(ctx context.Context, id string) (int, error) {
	var seq int
	err := s.pool.QueryRow(ctx, `
		SELECT seq FROM messages
		WHERE session_id = $1::uuid AND role = 'user'
		ORDER BY seq DESC LIMIT 1`, id).Scan(&seq)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNoLastUserMessage
	}
	if err != nil {
		return 0, fmt.Errorf("store: last user seq: %w", err)
	}
	return seq, nil
}
