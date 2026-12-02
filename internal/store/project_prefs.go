package store

import (
	"context"
	"fmt"
	"time"
)

// ProjectPref is one stored sidebar layout row (migration 0015_project_prefs).
// Path is an absolute display key only: the folder on disk is never renamed.
// Label is the trimmed page label ("" means "use the folder name"), Parent is
// the absolute path of another top-level project ("" for a top-level row).
type ProjectPref struct {
	Profile   string
	Path      string
	Label     string
	Hidden    bool
	Position  int
	Parent    string
	UpdatedAt time.Time
}

// ProjectPrefs lists one profile's project preferences ordered by position and
// then path. Only rows of that profile are visible; another profile's rows are
// never returned.
func (s *Store) ProjectPrefs(ctx context.Context, profile string) ([]ProjectPref, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT profile, path, label, hidden, position, parent, updated_at
		FROM project_prefs WHERE profile = $1
		ORDER BY position, path`, profile)
	if err != nil {
		return nil, fmt.Errorf("store: project prefs: %w", err)
	}
	defer rows.Close()
	prefs := make([]ProjectPref, 0, 8)
	for rows.Next() {
		var pref ProjectPref
		if err := rows.Scan(&pref.Profile, &pref.Path, &pref.Label, &pref.Hidden, &pref.Position, &pref.Parent, &pref.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: project prefs scan: %w", err)
		}
		prefs = append(prefs, pref)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: project prefs rows: %w", err)
	}
	return prefs, nil
}

// SaveProjectPref upserts one row: every supplied field is written, the position
// is written only when the row is new (an edit never reorders the sidebar), and
// updated_at is refreshed. It returns the stored row.
func (s *Store) SaveProjectPref(ctx context.Context, pref ProjectPref) (ProjectPref, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	var out ProjectPref
	err := s.pool.QueryRow(ctx, `
		INSERT INTO project_prefs (profile, path, label, hidden, position, parent, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, now())
		ON CONFLICT (profile, path) DO UPDATE SET
			label = EXCLUDED.label,
			hidden = EXCLUDED.hidden,
			parent = EXCLUDED.parent,
			updated_at = now()
		RETURNING profile, path, label, hidden, position, parent, updated_at`,
		pref.Profile, pref.Path, pref.Label, pref.Hidden, pref.Position, pref.Parent).
		Scan(&out.Profile, &out.Path, &out.Label, &out.Hidden, &out.Position, &out.Parent, &out.UpdatedAt)
	if err != nil {
		return ProjectPref{}, fmt.Errorf("store: save project pref: %w", err)
	}
	return out, nil
}

// ReorderProjectPrefs assigns positions 0..n-1 in the given path order and
// returns the full profile list. Paths without a stored row are created with
// the documented defaults, so the page can order a project before it has any
// preference. It is one transaction.
func (s *Store) ReorderProjectPrefs(ctx context.Context, profile string, paths []string) ([]ProjectPref, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: reorder project prefs begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if len(paths) > 0 {
		if _, err := tx.Exec(ctx, `
			INSERT INTO project_prefs (profile, path, position)
			SELECT $1, path, ordinality - 1
			FROM unnest($2::text[]) WITH ORDINALITY AS ordered(path, ordinality)
			ON CONFLICT (profile, path) DO NOTHING`, profile, paths); err != nil {
			return nil, fmt.Errorf("store: reorder project prefs create: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE project_prefs SET
				position = ordered.ordinality - 1,
				updated_at = now()
			FROM unnest($2::text[]) WITH ORDINALITY AS ordered(path, ordinality)
			WHERE project_prefs.profile = $1 AND project_prefs.path = ordered.path`, profile, paths); err != nil {
			return nil, fmt.Errorf("store: reorder project prefs positions: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("store: reorder project prefs commit: %w", err)
	}
	return s.ProjectPrefs(ctx, profile)
}
