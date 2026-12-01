package session

import (
	"context"
	"errors"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

var errNoStore = errors.New("session: no store")

// RecorderService is the write side memory.Guard needs: transcript appends,
// actions, file changes, the web cache and facts. The store.Store type and the
// in-memory backend both implement it.
type RecorderService interface {
	NextSeq(ctx context.Context, sessionID string) (int, error)
	AppendMessage(ctx context.Context, sessionID string, seq int, m store.Message) error
	TouchSession(ctx context.Context, id string) error
	RecordAction(ctx context.Context, a store.ActionIn) error
	RecordFileChange(ctx context.Context, c store.FileChangeIn) error
	GetWebCache(ctx context.Context, url string) (title, text string, ok bool, err error)
	PutWebCache(ctx context.Context, url, title, text string, ttl time.Duration) error
	AddUserFact(ctx context.Context, profile, fact, source string) (int64, error)
	AddProjectFact(ctx context.Context, projectID int64, fact string, sourceSession *string) (int64, error)
	Close()
}

// Service is the session service contract used by the turn pipeline and the
// read-only command paths. It is small on purpose: only the calls those paths
// make are here. RAG chunk storage, welcome queries and stats reports stay on
// the Postgres store for now and are listed in docs/architecture.md.
type Service interface {
	RecorderService
	UpsertProject(ctx context.Context, root string, kinds, commands []string) (int64, error)
	CreateSession(ctx context.Context, ns store.NewSession) (string, error)
	RecentSessions(ctx context.Context, profile string, projectID *int64, cwd string, idle time.Duration, limit int) ([]store.RecentSession, error)
	EndSession(ctx context.Context, id, status string) error
	UpdateSessionRoute(ctx context.Context, id, mode, model string, projectID *int64) error
	SessionByID(ctx context.Context, id string) (store.Session, error)
	LoadMessages(ctx context.Context, sessionID string) ([]store.Message, error)
	SetCompact(ctx context.Context, id string, upto int, summary string) error
	ListFacts(ctx context.Context, profile string, projectID *int64) (user, project []store.Fact, err error)
	NumberedSessions(ctx context.Context, profile string, projectID *int64, cwd string, limit int, hereOnly bool) ([]store.ListedSession, error)
	ListFileChanges(ctx context.Context, sessionID string) ([]store.FileChangeRow, error)
	DeleteFact(ctx context.Context, scope string, id int64) error
	ListActions(ctx context.Context, sessionID string) ([]store.ActionRow, error)
	RecentShellOutputs(ctx context.Context, profile string, limit int) ([]string, error)
	CloseSessions(ctx context.Context, profile string, projectID *int64, cwd string) (int64, error)
	UsageReport(ctx context.Context, since *time.Time) (store.UsageReport, error)
	SchemaVersion(ctx context.Context) (int, error)
	WelcomeMemory(ctx context.Context, profile string, projectID *int64) (facts, sessions int, err error)
	WelcomeRecent(ctx context.Context, profile string, projectID *int64, cwd string, limit int) (display []store.WelcomeRow, latest store.WelcomeRow, hasLatest bool, err error)
	ModelRate(ctx context.Context, model string, lastN int) (*float64, error)
	PruneIfDue(ctx context.Context, retentionDays int) error
}
