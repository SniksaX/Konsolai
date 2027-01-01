package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// ErrSessionNotFound is the history not-found sentinel: the id is unknown, is
// not a session id at all, or belongs to another profile. Callers answer 404.
var ErrSessionNotFound = errors.New("store: session not found")

// HistoryCounts is how many rows one history operation removed. Sessions is 1
// for a single delete and N for a clear. Fact counters are non-zero only when
// the operation asked to include facts; a single delete never deletes facts.
type HistoryCounts struct {
	Sessions     int64
	Messages     int64
	Actions      int64
	FileChanges  int64
	TurnStats    int64
	UserFacts    int64
	ProjectFacts int64
}

// ProjectIDByRoot resolves an existing project row by its root path without
// creating one. The history scope uses it so a clear never upserts a project as
// a side effect.
func (s *Store) ProjectIDByRoot(ctx context.Context, root string) (int64, bool, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	var id int64
	err := s.pool.QueryRow(ctx, `SELECT id FROM projects WHERE root = $1`, root).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("store: project by root: %w", err)
	}
	return id, true, nil
}

// DeleteSessionHistory removes one session of the profile and, by the schema's
// cascade, its messages, actions, file changes and turn_stats. Facts are never
// deleted here; project_facts.source_session is set NULL by the foreign key.
// A missing (or another profile's) id returns ErrSessionNotFound.
func (s *Store) DeleteSessionHistory(ctx context.Context, profile, id string) (HistoryCounts, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return HistoryCounts{}, fmt.Errorf("store: delete session: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var sessionID string
	err = tx.QueryRow(ctx, `
		SELECT id::text FROM sessions
		WHERE id = $1::uuid AND profile = $2
		FOR UPDATE`, id, profile).Scan(&sessionID)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return HistoryCounts{}, ErrSessionNotFound
	}
	if err != nil {
		return HistoryCounts{}, fmt.Errorf("store: delete session: find: %w", err)
	}
	counts, err := countSessionHistory(ctx, tx, []string{sessionID})
	if err != nil {
		return HistoryCounts{}, err
	}
	if err := deleteSessionChunks(ctx, tx, []string{sessionID}); err != nil {
		return HistoryCounts{}, err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM sessions WHERE id = $1::uuid AND profile = $2`, sessionID, profile); err != nil {
		return HistoryCounts{}, fmt.Errorf("store: delete session: %w", err)
	}
	counts.Sessions = 1
	if err := tx.Commit(ctx); err != nil {
		return HistoryCounts{}, fmt.Errorf("store: delete session: commit: %w", err)
	}
	deletePictures(sessionID)
	return counts, nil
}

// ClearSessionHistory removes every session in one history scope and returns
// the removed row counts. The scope is the same rule the session list uses:
// all sessions of the profile when all is true; otherwise the sessions of
// projectID when it is set, else the sessions whose cwd equals cwd. A chat is
// only in the scope of all, and so is a conversation with a team.
//
// Facts are kept unless includeFacts is true:
//   - scope "project": the project_facts rows of projectID are deleted; the
//     profile's user_facts rows are kept.
//   - scope "all": the profile's user_facts rows are deleted, plus the
//     project_facts rows of every project that owns at least one session of the
//     profile. Facts of projects the profile never used are kept.
func (s *Store) ClearSessionHistory(ctx context.Context, profile string, projectID *int64, cwd string, all, includeFacts bool) (HistoryCounts, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return HistoryCounts{}, fmt.Errorf("store: clear sessions: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var rows pgx.Rows
	switch {
	case all:
		rows, err = tx.Query(ctx, `
			SELECT id::text, project_id FROM sessions
			WHERE profile = $1
			FOR UPDATE`, profile)
	case projectID != nil:
		rows, err = tx.Query(ctx, `
			SELECT id::text, project_id FROM sessions
			WHERE profile = $1 AND project_id = $2 AND team_id IS NULL
			FOR UPDATE`, profile, *projectID)
	default:
		rows, err = tx.Query(ctx, `
			SELECT id::text, project_id FROM sessions
			WHERE profile = $1 AND cwd = $2 AND kind <> 'chat' AND team_id IS NULL
			FOR UPDATE`, profile, cwd)
	}
	if err != nil {
		return HistoryCounts{}, fmt.Errorf("store: clear sessions: select: %w", err)
	}
	ids := make([]string, 0, 16)
	projectIDs := make([]int64, 0, 4)
	seenProject := map[int64]struct{}{}
	for rows.Next() {
		var id string
		var pid *int64
		if err := rows.Scan(&id, &pid); err != nil {
			rows.Close()
			return HistoryCounts{}, fmt.Errorf("store: clear sessions: scan: %w", err)
		}
		ids = append(ids, id)
		if pid != nil {
			if _, ok := seenProject[*pid]; !ok {
				seenProject[*pid] = struct{}{}
				projectIDs = append(projectIDs, *pid)
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return HistoryCounts{}, fmt.Errorf("store: clear sessions: rows: %w", err)
	}

	counts, err := countSessionHistory(ctx, tx, ids)
	if err != nil {
		return HistoryCounts{}, err
	}
	counts.Sessions = int64(len(ids))

	if includeFacts {
		if all {
			// The profile's user facts plus the facts of every project its
			// sessions belong to.
			var allProjectIDs []int64
			if err := tx.QueryRow(ctx, `
				SELECT COALESCE(array_agg(DISTINCT project_id), ARRAY[]::bigint[])
				FROM sessions WHERE profile = $1 AND project_id IS NOT NULL`, profile).Scan(&allProjectIDs); err != nil {
				return HistoryCounts{}, fmt.Errorf("store: clear sessions: project facts scope: %w", err)
			}
			tag, err := tx.Exec(ctx, `DELETE FROM user_facts WHERE profile = $1`, profile)
			if err != nil {
				return HistoryCounts{}, fmt.Errorf("store: clear sessions: user facts: %w", err)
			}
			counts.UserFacts = tag.RowsAffected()
			if len(allProjectIDs) > 0 {
				tag, err = tx.Exec(ctx, `DELETE FROM project_facts WHERE project_id = ANY($1)`, allProjectIDs)
				if err != nil {
					return HistoryCounts{}, fmt.Errorf("store: clear sessions: project facts: %w", err)
				}
				counts.ProjectFacts = tag.RowsAffected()
			}
		} else if projectID != nil {
			tag, err := tx.Exec(ctx, `DELETE FROM project_facts WHERE project_id = $1`, *projectID)
			if err != nil {
				return HistoryCounts{}, fmt.Errorf("store: clear sessions: project facts: %w", err)
			}
			counts.ProjectFacts = tag.RowsAffected()
		}
	}

	if len(ids) > 0 {
		if err := deleteSessionChunks(ctx, tx, ids); err != nil {
			return HistoryCounts{}, err
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM sessions WHERE id IN (SELECT unnest($1::text[])::uuid)`, ids); err != nil {
			return HistoryCounts{}, fmt.Errorf("store: clear sessions: delete: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return HistoryCounts{}, fmt.Errorf("store: clear sessions: commit: %w", err)
	}
	deletePictures(ids...)
	return counts, nil
}

// deletePictures removes the picture files and the kept model calls of deleted
// sessions. The rows are gone already, so a failure is only logged.
func deletePictures(ids ...string) {
	for _, id := range ids {
		if err := pictures.Delete(id); err != nil {
			trace.Error("store", "delete pictures", "session", id, "error", err)
		}
		if err := trace.DeleteCalls(id); err != nil {
			trace.Error("store", "delete model calls", "session", id, "error", err)
		}
	}
}

// RenameSessionTitle updates only the title of one session of the profile and
// returns the stored (redacted) title. No other column changes, so a rename
// never reorders the session list. A missing id returns ErrSessionNotFound.
func (s *Store) RenameSessionTitle(ctx context.Context, profile, id, title string) (string, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	stored := redact.String(title)
	tag, err := s.pool.Exec(ctx, `
		UPDATE sessions SET title = $3
		WHERE id = $1::uuid AND profile = $2`, id, profile, stored)
	if isInvalidUUID(err) {
		return "", ErrSessionNotFound
	}
	if err != nil {
		return "", fmt.Errorf("store: rename session: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return "", ErrSessionNotFound
	}
	return stored, nil
}

// countSessionHistory counts the child rows of the doomed sessions before the
// parent delete cascades them. An empty id list returns zero counts.
func countSessionHistory(ctx context.Context, tx pgx.Tx, ids []string) (HistoryCounts, error) {
	if len(ids) == 0 {
		return HistoryCounts{}, nil
	}
	var counts HistoryCounts
	err := tx.QueryRow(ctx, `
		SELECT
		  (SELECT count(*) FROM messages     WHERE session_id IN (SELECT unnest($1::text[])::uuid)),
		  (SELECT count(*) FROM actions      WHERE session_id IN (SELECT unnest($1::text[])::uuid)),
		  (SELECT count(*) FROM file_changes WHERE session_id IN (SELECT unnest($1::text[])::uuid)),
		  (SELECT count(*) FROM turn_stats   WHERE session_id IN (SELECT unnest($1::text[])::uuid))`,
		ids).Scan(&counts.Messages, &counts.Actions, &counts.FileChanges, &counts.TurnStats)
	if err != nil {
		return HistoryCounts{}, fmt.Errorf("store: history counts: %w", err)
	}
	return counts, nil
}

// isInvalidUUID reports whether err is Postgres rejecting a malformed uuid cast
// (22P02). History callers treat that exactly like an unknown session.
func isInvalidUUID(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}
