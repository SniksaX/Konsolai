package session

import (
	"context"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// Postgres is the session service over the existing store. It is a thin
// wrapper: every method delegates unchanged, so the database behaviour is the
// v0.5.1 behaviour.
type Postgres struct {
	s *store.Store
}

// NewPostgres wraps an existing store. A nil store yields a service whose
// calls fail rather than a panic.
func NewPostgres(s *store.Store) *Postgres { return &Postgres{s: s} }

func (p *Postgres) store() (*store.Store, error) {
	if p == nil || p.s == nil {
		return nil, errNoStore
	}
	return p.s, nil
}

func (p *Postgres) NextSeq(ctx context.Context, sessionID string) (int, error) {
	s, err := p.store()
	if err != nil {
		return 0, err
	}
	return s.NextSeq(ctx, sessionID)
}

func (p *Postgres) AppendMessage(ctx context.Context, sessionID string, seq int, m store.Message) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.AppendMessage(ctx, sessionID, seq, m)
}

func (p *Postgres) TouchSession(ctx context.Context, id string) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.TouchSession(ctx, id)
}

func (p *Postgres) RecordAction(ctx context.Context, a store.ActionIn) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.RecordAction(ctx, a)
}

func (p *Postgres) RecordFileChange(ctx context.Context, c store.FileChangeIn) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.RecordFileChange(ctx, c)
}

func (p *Postgres) GetWebCache(ctx context.Context, url string) (title, text string, ok bool, err error) {
	s, err := p.store()
	if err != nil {
		return "", "", false, err
	}
	return s.GetWebCache(ctx, url)
}

func (p *Postgres) PutWebCache(ctx context.Context, url, title, text string, ttl time.Duration) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.PutWebCache(ctx, url, title, text, ttl)
}

func (p *Postgres) AddUserFact(ctx context.Context, profile, fact, source string) (int64, error) {
	s, err := p.store()
	if err != nil {
		return 0, err
	}
	return s.AddUserFact(ctx, profile, fact, source)
}

func (p *Postgres) AddProjectFact(ctx context.Context, projectID int64, fact string, sourceSession *string) (int64, error) {
	s, err := p.store()
	if err != nil {
		return 0, err
	}
	return s.AddProjectFact(ctx, projectID, fact, sourceSession)
}

func (p *Postgres) UpsertProject(ctx context.Context, root string, kinds, commands []string) (int64, error) {
	s, err := p.store()
	if err != nil {
		return 0, err
	}
	return s.UpsertProject(ctx, root, kinds, commands)
}

func (p *Postgres) CreateSession(ctx context.Context, ns store.NewSession) (string, error) {
	s, err := p.store()
	if err != nil {
		return "", err
	}
	return s.CreateSession(ctx, ns)
}

func (p *Postgres) RecentSessions(ctx context.Context, profile string, projectID *int64, cwd string, idle time.Duration, limit int) ([]store.RecentSession, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.RecentSessions(ctx, profile, projectID, cwd, idle, limit)
}

func (p *Postgres) EndSession(ctx context.Context, id, status string) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.EndSession(ctx, id, status)
}

func (p *Postgres) SessionByID(ctx context.Context, id string) (store.Session, error) {
	s, err := p.store()
	if err != nil {
		return store.Session{}, err
	}
	return s.SessionByID(ctx, id)
}

func (p *Postgres) LoadMessages(ctx context.Context, sessionID string) ([]store.Message, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.LoadMessages(ctx, sessionID)
}

func (p *Postgres) SetCompact(ctx context.Context, id string, upto int, summary string) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.SetCompact(ctx, id, upto, summary)
}

func (p *Postgres) ListFacts(ctx context.Context, profile string, projectID *int64) (user, project []store.Fact, err error) {
	s, err := p.store()
	if err != nil {
		return nil, nil, err
	}
	return s.ListFacts(ctx, profile, projectID)
}

func (p *Postgres) NumberedSessions(ctx context.Context, profile string, projectID *int64, cwd string, limit int, hereOnly bool) ([]store.ListedSession, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.NumberedSessions(ctx, profile, projectID, cwd, limit, hereOnly)
}

func (p *Postgres) ListFileChanges(ctx context.Context, sessionID string) ([]store.FileChangeRow, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.ListFileChanges(ctx, sessionID)
}

func (p *Postgres) DeleteFact(ctx context.Context, scope string, id int64) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.DeleteFact(ctx, scope, id)
}

func (p *Postgres) Close() {
	if p != nil && p.s != nil {
		p.s.Close()
	}
}
