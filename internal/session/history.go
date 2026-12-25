package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/store"
)

// Session title contract for the page's rename dialog. The page validates the
// same limits and the server re-validates before writing; the terminal does not
// rename.
const (
	MaxSessionTitleRunes = 120
	MinSessionTitleRunes = 1
)

var (
	// ErrSessionNotFound is the history not-found sentinel: an unknown id, a
	// malformed id or another profile's session. The page answers 404 on it.
	ErrSessionNotFound = store.ErrSessionNotFound
	// ErrNotChat is a session that has a folder already.
	ErrNotChat = store.ErrNotChat
	// ErrEmptyTitle and ErrTitleTooLong map to the page's 400 messages.
	ErrEmptyTitle   = errors.New("session: title is required (1-120 characters)")
	ErrTitleTooLong = errors.New("session: title is too long (max 120 characters)")
)

// HistoryCounts is how many rows one history operation removed. The session
// service re-exports the store type so the web and command adapters share one
// shape without importing the store.
type HistoryCounts = store.HistoryCounts

// autoTitleRunes is the length of a title made from the first message.
const autoTitleRunes = 80

// AutoTitle makes the title of a session from its first message. A long one ends
// after a whole word, with an ellipsis. One that is a single long word is only
// cut.
func AutoTitle(message string) string {
	runes := []rune(message)
	if len(runes) <= autoTitleRunes {
		return message
	}
	cut := string(runes[:autoTitleRunes])
	at := strings.LastIndexFunc(cut, unicode.IsSpace)
	if at <= 0 {
		return cut
	}
	return strings.TrimSpace(cut[:at]) + "…"
}

// CleanSessionTitle normalizes one page rename: every Unicode control rune is
// stripped, the result is trimmed, and it must then be 1..120 runes. Stripping
// never fails, so a title made only of control characters reports ErrEmptyTitle.
func CleanSessionTitle(raw string) (string, error) {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, raw)
	clean = strings.TrimSpace(clean)
	n := utf8.RuneCountInString(clean)
	if n < MinSessionTitleRunes {
		return "", ErrEmptyTitle
	}
	if n > MaxSessionTitleRunes {
		return "", ErrTitleTooLong
	}
	return clean, nil
}

// historyProjectRoot is the git work-tree root of cwd, or "" when cwd is not
// inside a project. It is the same project rule the session list and the
// terminal's Here flag use: a project exists only for a git work tree.
func historyProjectRoot(cwd string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return ""
	}
	root := repo.Root(cwd)
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return ""
	}
	return root
}

// historyProjectID resolves the project id of cwd without creating a project
// row (a clear must not upsert one as a side effect).
func historyProjectID(ctx context.Context, st *store.Store, cwd string) (*int64, error) {
	root := historyProjectRoot(cwd)
	if root == "" {
		return nil, nil
	}
	id, ok, err := st.ProjectIDByRoot(ctx, root)
	if err != nil || !ok {
		return nil, err
	}
	return &id, nil
}

// DeleteSession removes one session of the profile and, by the schema cascade,
// its messages, actions, file changes and turn stats. Facts are never deleted;
// a project fact that pointed at the session keeps existing with no source.
func (p *Postgres) DeleteSession(ctx context.Context, profile, id string) (HistoryCounts, error) {
	st, err := p.store()
	if err != nil {
		return HistoryCounts{}, err
	}
	return st.DeleteSessionHistory(ctx, profile, id)
}

// ClearSessions removes one history scope: every session of the profile when
// all is true, otherwise the sessions of cwd's project (or of cwd itself when
// cwd is not inside a project). Facts are kept unless includeFacts is true; see
// store.ClearSessionHistory for the exact fact rules.
func (p *Postgres) ClearSessions(ctx context.Context, profile, cwd string, all, includeFacts bool) (HistoryCounts, error) {
	st, err := p.store()
	if err != nil {
		return HistoryCounts{}, err
	}
	pid, err := historyProjectID(ctx, st, cwd)
	if err != nil {
		return HistoryCounts{}, err
	}
	return st.ClearSessionHistory(ctx, profile, pid, cwd, all, includeFacts)
}

// RenameSession changes only the title of one session of the profile and
// returns the stored (redacted) title. A missing or foreign id returns
// ErrSessionNotFound.
func (p *Postgres) RenameSession(ctx context.Context, profile, id, title string) (string, error) {
	st, err := p.store()
	if err != nil {
		return "", err
	}
	return st.RenameSessionTitle(ctx, profile, id, title)
}

// DeleteSession is the in-memory counterpart: it drops the session, its
// messages, actions and file changes, and clears the source of project facts
// that pointed at it. The in-memory backend does not store turn stats, so that
// counter is always 0. Facts are never deleted here.
func (m *Memory) DeleteSession(_ context.Context, profile, id string) (HistoryCounts, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return HistoryCounts{}, err
	}
	s, ok := m.sessions[id]
	if !ok || s.Profile != profile {
		return HistoryCounts{}, ErrSessionNotFound
	}
	counts := HistoryCounts{Sessions: 1, Messages: int64(len(s.messages)), Actions: int64(len(m.actions[id])), FileChanges: int64(len(m.files[id]))}
	m.forget(id)
	for _, list := range m.projFacts {
		for i := range list {
			if list[i].Source == id {
				list[i].Source = ""
			}
		}
	}
	return counts, nil
}

// OpenInFolder makes a chat a code session in cwd, see store.OpenInFolder.
func (p *Postgres) OpenInFolder(ctx context.Context, profile, id, cwd string, projectID *int64) error {
	st, err := p.store()
	if err != nil {
		return err
	}
	return st.OpenInFolder(ctx, profile, id, cwd, projectID)
}

// OpenInFolder is the in-memory counterpart.
func (m *Memory) OpenInFolder(_ context.Context, profile, id, cwd string, projectID *int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	s, ok := m.sessions[id]
	switch {
	case !ok || s.Profile != profile:
		return ErrSessionNotFound
	case s.Kind != store.KindChat:
		return ErrNotChat
	}
	s.Kind, s.CWD, s.ProjectID = store.KindCode, cwd, projectID
	return nil
}

// ClearSessions is the in-memory counterpart of Postgres.ClearSessions. The
// in-memory backend does not track profiles on user facts (ListFacts already
// returns every user fact), so scope "all" with includeFacts removes every
// in-memory user fact; project facts are removed for the projects that owned a
// cleared session. Turn stats are not stored, so that counter is always 0.
func (m *Memory) ClearSessions(_ context.Context, profile, cwd string, all, includeFacts bool) (HistoryCounts, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return HistoryCounts{}, err
	}
	var pid *int64
	if root := historyProjectRoot(cwd); root != "" {
		if id, ok := m.projBy[root]; ok {
			pid = &id
		}
	}
	var doomed []string
	projectIDs := make([]int64, 0, 4)
	seenProject := map[int64]struct{}{}
	for _, id := range m.sortedIDs() {
		s := m.sessions[id]
		if s.Profile != profile {
			continue
		}
		if !all && !here(pid, cwd, s.Session) {
			continue
		}
		doomed = append(doomed, id)
		if s.ProjectID != nil {
			if _, ok := seenProject[*s.ProjectID]; !ok {
				seenProject[*s.ProjectID] = struct{}{}
				projectIDs = append(projectIDs, *s.ProjectID)
			}
		}
	}
	var counts HistoryCounts
	counts.Sessions = int64(len(doomed))
	for _, id := range doomed {
		counts.Messages += int64(len(m.sessions[id].messages))
		counts.Actions += int64(len(m.actions[id]))
		counts.FileChanges += int64(len(m.files[id]))
		m.forget(id)
	}
	if includeFacts {
		switch {
		case all:
			counts.UserFacts = int64(len(m.userFacts))
			m.userFacts = nil
			for _, projectID := range projectIDs {
				counts.ProjectFacts += int64(len(m.projFacts[projectID]))
				delete(m.projFacts, projectID)
			}
		case pid != nil:
			counts.ProjectFacts = int64(len(m.projFacts[*pid]))
			delete(m.projFacts, *pid)
		}
	}
	return counts, nil
}

// RenameSession is the in-memory counterpart: only the title changes, so the
// session keeps its position in the list.
func (m *Memory) RenameSession(_ context.Context, profile, id, title string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return "", err
	}
	s, ok := m.sessions[id]
	if !ok || s.Profile != profile {
		return "", ErrSessionNotFound
	}
	s.Title = redact.String(title)
	return s.Title, nil
}
