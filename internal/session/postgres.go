package session

import (
	"context"
	"encoding/json"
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

// RecordLLMCall delegates to the store's additive llm_calls table (F9).
func (p *Postgres) RecordLLMCall(ctx context.Context, sessionID string, call store.LLMCall) (int, error) {
	s, err := p.store()
	if err != nil {
		return 0, err
	}
	return s.RecordLLMCall(ctx, sessionID, call)
}

// ListLLMCalls delegates to the store's additive llm_calls table (F9).
func (p *Postgres) ListLLMCalls(ctx context.Context, sessionID string) ([]store.LLMCall, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.ListLLMCalls(ctx, sessionID)
}

func (p *Postgres) UpdateSessionRoute(ctx context.Context, id, mode, model string, projectID *int64) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.UpdateSessionRoute(ctx, id, mode, model, projectID)
}

func (p *Postgres) UnknownOwnerActiveSessions(ctx context.Context, profile string, before time.Time) ([]store.UnknownOwnerSession, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.UnknownOwnerActiveSessions(ctx, profile, before)
}

func (p *Postgres) CloseSessionsAborted(ctx context.Context, ids []string) (int64, error) {
	s, err := p.store()
	if err != nil {
		return 0, err
	}
	return s.CloseSessionsAborted(ctx, ids)
}

func (p *Postgres) TouchSession(ctx context.Context, id string) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.TouchSession(ctx, id)
}

// SetSessionOwner records the owning process on the stored session row.
func (p *Postgres) SetSessionOwner(ctx context.Context, id string, o store.Owner) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.SetSessionOwner(ctx, id, o)
}

// CloseDeadOwnedSessions closes the rows whose recorded owner process is dead;
// see store.CloseDeadOwnedSessions for the exact rules.
func (p *Postgres) CloseDeadOwnedSessions(ctx context.Context, me store.Owner, unknownOlderThan time.Duration) (int64, error) {
	s, err := p.store()
	if err != nil {
		return 0, err
	}
	return s.CloseDeadOwnedSessions(ctx, me, unknownOlderThan)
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

// SetSessionLastReason stores the sanitized last failure reason on the session
// (WEB-31b); an empty reason clears it.
func (p *Postgres) SetSessionLastReason(ctx context.Context, id, reason string) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.SetSessionLastReason(ctx, id, reason)
}

// SetSessionApprovalMode writes one stored session's page approval mode (R3).
func (p *Postgres) SetSessionApprovalMode(ctx context.Context, id, mode string) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.SetSessionApprovalMode(ctx, id, mode)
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

// LoadMessagesPage loads one bounded page of stored messages, oldest→newest
// inside the page; beforeSeq is the exclusive upper bound for older pages.
func (p *Postgres) LoadMessagesPage(ctx context.Context, sessionID string, limit, beforeSeq int) ([]store.Message, bool, error) {
	s, err := p.store()
	if err != nil {
		return nil, false, err
	}
	return s.LoadMessagesPage(ctx, sessionID, limit, beforeSeq)
}

// ListActionsPage loads the newest bounded page of stored actions.
func (p *Postgres) ListActionsPage(ctx context.Context, sessionID string, limit int) ([]store.ActionRow, bool, error) {
	s, err := p.store()
	if err != nil {
		return nil, false, err
	}
	return s.ListActionsPage(ctx, sessionID, limit)
}

// ListFileChangesPage loads the newest bounded page of stored file changes.
func (p *Postgres) ListFileChangesPage(ctx context.Context, sessionID string, limit int) ([]store.FileChangeRow, bool, error) {
	s, err := p.store()
	if err != nil {
		return nil, false, err
	}
	return s.ListFileChangesPage(ctx, sessionID, limit)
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

func (p *Postgres) SessionsOfKind(ctx context.Context, profile, kind, cwd string, limit int) ([]store.ListedSession, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.SessionsOfKind(ctx, profile, kind, cwd, limit)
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

func (p *Postgres) ListActions(ctx context.Context, sessionID string) ([]store.ActionRow, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.ListActions(ctx, sessionID)
}

func (p *Postgres) RecentShellOutputs(ctx context.Context, profile string, limit int) ([]string, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.RecentShellOutputs(ctx, profile, limit)
}

func (p *Postgres) CloseSessions(ctx context.Context, profile string, projectID *int64, cwd string) (int64, error) {
	s, err := p.store()
	if err != nil {
		return 0, err
	}
	return s.CloseSessions(ctx, profile, projectID, cwd)
}

func (p *Postgres) UsageReport(ctx context.Context, since *time.Time) (store.UsageReport, error) {
	s, err := p.store()
	if err != nil {
		return store.UsageReport{}, err
	}
	return s.UsageReport(ctx, since)
}

func (p *Postgres) SchemaVersion(ctx context.Context) (int, error) {
	s, err := p.store()
	if err != nil {
		return 0, err
	}
	return s.SchemaVersion(ctx)
}

func (p *Postgres) WelcomeMemory(ctx context.Context, profile string, projectID *int64) (int, int, error) {
	s, err := p.store()
	if err != nil {
		return 0, 0, err
	}
	return s.WelcomeMemory(ctx, profile, projectID)
}

func (p *Postgres) WelcomeRecent(ctx context.Context, profile string, projectID *int64, cwd string, limit int) ([]store.WelcomeRow, store.WelcomeRow, bool, error) {
	s, err := p.store()
	if err != nil {
		return nil, store.WelcomeRow{}, false, err
	}
	return s.WelcomeRecent(ctx, profile, projectID, cwd, limit)
}

// LastArgs returns the arguments of the newest action row of one tool.
func (p *Postgres) LastArgs(ctx context.Context, sessionID, tool string) (json.RawMessage, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.LastArgs(ctx, sessionID, tool)
}

func (p *Postgres) ModelRate(ctx context.Context, model string, lastN int) (*float64, error) {
	s, err := p.store()
	if err != nil {
		return nil, err
	}
	return s.ModelRate(ctx, model, lastN)
}

func (p *Postgres) PruneIfDue(ctx context.Context, retentionDays int) error {
	s, err := p.store()
	if err != nil {
		return err
	}
	return s.PruneIfDue(ctx, retentionDays)
}
