package session

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/store"
)

// F4 sidebar project layout: the page's per-profile project preferences. The
// rows live in the additive project_prefs migration (0015) with an in-memory
// mirror, and the feature is human-only: no model tool reads or writes them.
// The path is an absolute display key only; the folder on disk is never renamed,
// moved or touched by any of these calls.
const (
	// MaxProjectLabelRunes is the page label limit after trimming; an empty label
	// means "use the folder name".
	MaxProjectLabelRunes = 80
)

var (
	// ErrInvalidProjectRequest maps to 400 "invalid project request": missing or
	// non-absolute path, a label above the limit, or a malformed body value.
	ErrInvalidProjectRequest = errors.New("session: invalid project request")
	// ErrInvalidProjectParent maps to 400 "invalid project parent": a parent that
	// is the row itself, is not absolute, is already nested, or would make the
	// edited row a parent of its own parent (more than one level).
	ErrInvalidProjectParent = errors.New("session: invalid project parent")
	// ErrInvalidProjectOrder maps to 400 "invalid project order": the order body
	// carries an empty, duplicated or non-absolute path.
	ErrInvalidProjectOrder = errors.New("session: invalid project order")
)

// ProjectPrefUpdate is one page upsert: Path is required; a nil field keeps the
// stored value (for a new row: empty label, hidden false, no parent). A parent
// pointer to "" explicitly clears the parent.
type ProjectPrefUpdate struct {
	Path   string
	Label  *string
	Hidden *bool
	Parent *string
}

// ProjectPrefsService is the optional session-service extension for F4. It is
// not folded into Service so parallel tracks can add their own optional
// extensions without editing the shared interface; the web route asserts it and
// answers the documented 501 when the wired adapter does not offer it.
type ProjectPrefsService interface {
	// ProjectPrefs lists one profile's rows ordered by position then path.
	ProjectPrefs(ctx context.Context, profile string) ([]store.ProjectPref, error)
	// UpsertProjectPref merges one update into the stored row (creating it when
	// absent) and returns the stored row. The position of an existing row never
	// changes; a new row goes after the current maximum.
	UpsertProjectPref(ctx context.Context, profile string, in ProjectPrefUpdate) (store.ProjectPref, error)
	// ReorderProjectPrefs writes positions 0..n-1 for the given path order,
	// materializing missing rows with the documented defaults, and returns the
	// full ordered list.
	ReorderProjectPrefs(ctx context.Context, profile string, paths []string) ([]store.ProjectPref, error)
}

// ProjectPrefPath validates and normalizes one display path: an absolute path
// (surrounding whitespace is trimmed; the rest is stored as given). An empty or
// relative path returns ErrInvalidProjectRequest.
func ProjectPrefPath(raw string) (string, error) {
	path := strings.TrimSpace(raw)
	if path == "" || !filepath.IsAbs(path) {
		return "", ErrInvalidProjectRequest
	}
	return path, nil
}

// projectPrefPosition returns the next position for a new row.
func projectPrefPosition(rows []store.ProjectPref) int {
	position := 0
	for _, row := range rows {
		if row.Position >= position {
			position = row.Position + 1
		}
	}
	return position
}

// mergeProjectPref applies one update to the current rows and returns the full
// row to store. It is shared by both backends so the response is identical.
func mergeProjectPref(rows []store.ProjectPref, profile string, in ProjectPrefUpdate) (store.ProjectPref, error) {
	path, err := ProjectPrefPath(in.Path)
	if err != nil {
		return store.ProjectPref{}, err
	}
	row := store.ProjectPref{Profile: profile, Path: path, UpdatedAt: time.Now()}
	existing := -1
	for index := range rows {
		if rows[index].Path == path {
			existing = index
			row.Label = rows[index].Label
			row.Hidden = rows[index].Hidden
			row.Position = rows[index].Position
			row.Parent = rows[index].Parent
		}
	}
	if in.Label != nil {
		label := strings.TrimSpace(*in.Label)
		if utf8.RuneCountInString(label) > MaxProjectLabelRunes {
			return store.ProjectPref{}, ErrInvalidProjectRequest
		}
		row.Label = label
	}
	if in.Hidden != nil {
		row.Hidden = *in.Hidden
	}
	if in.Parent != nil {
		parent := strings.TrimSpace(*in.Parent)
		if parent == "" {
			row.Parent = ""
		} else {
			clean, err := ProjectPrefPath(parent)
			if err != nil {
				return store.ProjectPref{}, ErrInvalidProjectParent
			}
			if clean == path {
				return store.ProjectPref{}, ErrInvalidProjectParent
			}
			// One level only: the parent must not itself have a parent, and the
			// edited row must not already be someone's parent (that would create a
			// two-level chain).
			for _, candidate := range rows {
				if candidate.Path == clean && candidate.Parent != "" {
					return store.ProjectPref{}, ErrInvalidProjectParent
				}
				if candidate.Parent == path {
					return store.ProjectPref{}, ErrInvalidProjectParent
				}
			}
			row.Parent = clean
		}
	}
	if existing < 0 {
		row.Position = projectPrefPosition(rows)
	}
	return row, nil
}

// cleanProjectOrder validates one order body: every path must be absolute and
// unique. An empty order is valid and changes nothing.
func cleanProjectOrder(paths []string) ([]string, error) {
	seen := make(map[string]bool, len(paths))
	clean := make([]string, 0, len(paths))
	for _, raw := range paths {
		path, err := ProjectPrefPath(raw)
		if err != nil {
			return nil, ErrInvalidProjectOrder
		}
		if seen[path] {
			return nil, ErrInvalidProjectOrder
		}
		seen[path] = true
		clean = append(clean, path)
	}
	return clean, nil
}

// sortProjectPrefs orders rows the way the page renders them: position then
// path, so equal positions are deterministic.
func sortProjectPrefs(rows []store.ProjectPref) []store.ProjectPref {
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Position != rows[j].Position {
			return rows[i].Position < rows[j].Position
		}
		return rows[i].Path < rows[j].Path
	})
	return rows
}

// ProjectPrefs lists the profile's rows.
func (m *Memory) ProjectPrefs(_ context.Context, profile string) ([]store.ProjectPref, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, err
	}
	rows := make([]store.ProjectPref, 0, len(m.projectPrefs[profile]))
	for _, row := range m.projectPrefs[profile] {
		rows = append(rows, row)
	}
	return sortProjectPrefs(rows), nil
}

// UpsertProjectPref merges one update into the memory mirror.
func (m *Memory) UpsertProjectPref(_ context.Context, profile string, in ProjectPrefUpdate) (store.ProjectPref, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return store.ProjectPref{}, err
	}
	rows, err := m.projectPrefRowsLocked(profile)
	if err != nil {
		return store.ProjectPref{}, err
	}
	row, err := mergeProjectPref(rows, profile, in)
	if err != nil {
		return store.ProjectPref{}, err
	}
	if m.projectPrefs[profile] == nil {
		m.projectPrefs[profile] = map[string]store.ProjectPref{}
	}
	m.projectPrefs[profile][row.Path] = row
	return row, nil
}

// ReorderProjectPrefs writes positions 0..n-1 in the given order.
func (m *Memory) ReorderProjectPrefs(_ context.Context, profile string, paths []string) ([]store.ProjectPref, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, err
	}
	clean, err := cleanProjectOrder(paths)
	if err != nil {
		return nil, err
	}
	if m.projectPrefs[profile] == nil {
		m.projectPrefs[profile] = map[string]store.ProjectPref{}
	}
	now := time.Now()
	for index, path := range clean {
		row := m.projectPrefs[profile][path]
		row.Profile = profile
		row.Path = path
		row.Position = index
		row.UpdatedAt = now
		m.projectPrefs[profile][path] = row
	}
	return sortProjectPrefs(m.projectPrefRowsLockedUnchecked(profile)), nil
}

// projectPrefRowsLocked returns the profile rows while the lock is held.
func (m *Memory) projectPrefRowsLocked(profile string) ([]store.ProjectPref, error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	return m.projectPrefRowsLockedUnchecked(profile), nil
}

// projectPrefRowsLockedUnchecked copies the profile rows; the caller holds the lock.
func (m *Memory) projectPrefRowsLockedUnchecked(profile string) []store.ProjectPref {
	rows := make([]store.ProjectPref, 0, len(m.projectPrefs[profile]))
	for _, row := range m.projectPrefs[profile] {
		rows = append(rows, row)
	}
	return sortProjectPrefs(rows)
}

// ProjectPrefs lists the profile's rows from Postgres.
func (p *Postgres) ProjectPrefs(ctx context.Context, profile string) ([]store.ProjectPref, error) {
	st, err := p.store()
	if err != nil {
		return nil, err
	}
	return st.ProjectPrefs(ctx, profile)
}

// UpsertProjectPref merges one update into the stored row.
func (p *Postgres) UpsertProjectPref(ctx context.Context, profile string, in ProjectPrefUpdate) (store.ProjectPref, error) {
	st, err := p.store()
	if err != nil {
		return store.ProjectPref{}, err
	}
	rows, err := st.ProjectPrefs(ctx, profile)
	if err != nil {
		return store.ProjectPref{}, err
	}
	row, err := mergeProjectPref(rows, profile, in)
	if err != nil {
		return store.ProjectPref{}, err
	}
	return st.SaveProjectPref(ctx, row)
}

// ReorderProjectPrefs writes positions 0..n-1 in the given order.
func (p *Postgres) ReorderProjectPrefs(ctx context.Context, profile string, paths []string) ([]store.ProjectPref, error) {
	st, err := p.store()
	if err != nil {
		return nil, err
	}
	clean, err := cleanProjectOrder(paths)
	if err != nil {
		return nil, err
	}
	return st.ReorderProjectPrefs(ctx, profile, clean)
}
