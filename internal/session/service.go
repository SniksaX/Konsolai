package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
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
	// SetSessionOwner records the process currently working on a session row and
	// refreshes its activity time; the startup cleanup uses it to tell a dead
	// owner from a live one.
	SetSessionOwner(ctx context.Context, id string, o store.Owner) error
	// CloseDeadOwnedSessions closes as aborted the active sessions whose owner
	// process is dead, bounded per call; see store.CloseDeadOwnedSessions.
	CloseDeadOwnedSessions(ctx context.Context, me store.Owner, unknownOlderThan time.Duration) (int64, error)
	UpdateSessionRoute(ctx context.Context, id, mode, model string, projectID *int64) error
	SessionByID(ctx context.Context, id string) (store.Session, error)
	LoadMessages(ctx context.Context, sessionID string) ([]store.Message, error)
	// LoadMessagesPage loads one bounded page of messages, oldest→newest inside
	// the page; a positive beforeSeq selects messages older than that seq and
	// the bool reports whether older messages remain.
	LoadMessagesPage(ctx context.Context, sessionID string, limit, beforeSeq int) ([]store.Message, bool, error)
	// ListActionsPage loads the newest bounded page of actions.
	ListActionsPage(ctx context.Context, sessionID string, limit int) ([]store.ActionRow, bool, error)
	// ListFileChangesPage loads the newest bounded page of file changes.
	ListFileChangesPage(ctx context.Context, sessionID string, limit int) ([]store.FileChangeRow, bool, error)
	SetCompact(ctx context.Context, id string, upto int, summary string) error
	ListFacts(ctx context.Context, profile string, projectID *int64) (user, project []store.Fact, err error)
	NumberedSessions(ctx context.Context, profile string, projectID *int64, cwd string, limit int, hereOnly bool) ([]store.ListedSession, error)
	// SessionsOfKind is NumberedSessions for code sessions or chats alone.
	SessionsOfKind(ctx context.Context, profile, kind, cwd string, limit int) ([]store.ListedSession, error)
	ListFileChanges(ctx context.Context, sessionID string) ([]store.FileChangeRow, error)
	DeleteFact(ctx context.Context, scope string, id int64) error
	ListActions(ctx context.Context, sessionID string) ([]store.ActionRow, error)
	// RecordLLMCall appends one model call for the deeper trajectory (F9).
	// Callers treat a failure as best-effort: it never changes the turn.
	RecordLLMCall(ctx context.Context, sessionID string, call store.LLMCall) (int, error)
	// ListLLMCalls returns every stored model call of one session in call order.
	ListLLMCalls(ctx context.Context, sessionID string) ([]store.LLMCall, error)
	// RecordAgentRun stores one read-only scout run (v0.8) behind a parent
	// "scout" tool call. Best-effort like RecordLLMCall; the row never reaches
	// messages, actions or turn stats.
	RecordAgentRun(ctx context.Context, sessionID string, run store.AgentRun) (int64, error)
	// ListAgentRuns returns every stored scout run of one session in turn order.
	ListAgentRuns(ctx context.Context, sessionID string) ([]store.AgentRun, error)
	RecentShellOutputs(ctx context.Context, profile string, limit int) ([]string, error)
	CloseSessions(ctx context.Context, profile string, projectID *int64, cwd string) (int64, error)
	UsageReport(ctx context.Context, since *time.Time) (store.UsageReport, error)
	// Usage sums the stored model calls of one profile per day, session and
	// model.
	Usage(ctx context.Context, profile string, days []store.UsageDay) ([]store.UsageRow, error)
	SchemaVersion(ctx context.Context) (int, error)
	WelcomeMemory(ctx context.Context, profile string, projectID *int64) (facts, sessions int, err error)
	WelcomeRecent(ctx context.Context, profile string, projectID *int64, cwd string, limit int) (display []store.WelcomeRow, latest store.WelcomeRow, hasLatest bool, err error)
	ModelRate(ctx context.Context, model string, lastN int) (*float64, error)
	PruneIfDue(ctx context.Context, retentionDays int) error

	// DeleteSession removes one session of the profile and, by the schema
	// cascade, its messages, actions, file changes and turn stats. Facts are
	// never deleted; a project fact's source_session becomes NULL. An unknown,
	// malformed or foreign id returns ErrSessionNotFound.
	DeleteSession(ctx context.Context, profile, id string) (HistoryCounts, error)
	// ClearSessions removes one history scope: every session of the profile when
	// all is true, otherwise the sessions of cwd's project (or of cwd itself
	// when cwd is not inside a project). Facts are kept unless includeFacts is
	// true; the exact fact rules are documented on the backends.
	ClearSessions(ctx context.Context, profile, cwd string, all, includeFacts bool) (HistoryCounts, error)
	// RenameSession changes only the title of one session of the profile and
	// returns the stored (redacted) title. A missing or foreign id returns
	// ErrSessionNotFound.
	RenameSession(ctx context.Context, profile, id, title string) (string, error)
	// OpenInFolder makes a chat a code session in cwd and keeps all it has. A
	// code session returns ErrNotChat, a missing or foreign id ErrSessionNotFound.
	OpenInFolder(ctx context.Context, profile, id, cwd string, projectID *int64) error
	// SetSessionApprovalMode stores one session's page approval mode ("ask" or
	// "all_safe", migration 0013). No other column changes and a mode change
	// never reorders the session list. An unknown mode returns
	// ErrInvalidApprovalMode; a missing id returns ErrSessionNotFound.
	SetSessionApprovalMode(ctx context.Context, id, mode string) error

	// RegeneratePoint reads the last stored user message of one session of the
	// profile and the still-applied file changes recorded after it (the files
	// the replaced answer changed). An unknown or foreign id returns
	// ErrSessionNotFound; a session with no user message returns
	// ErrNoLastUserMessage.
	RegeneratePoint(ctx context.Context, profile, id string) (RegeneratePoint, error)
	// RegenerateFileChanges lists the still-applied file changes after the last
	// user message, newest first: the rows the /undo machinery reverts when the
	// page asked to undo them before the regenerate.
	RegenerateFileChanges(ctx context.Context, profile, id string) ([]store.FileChangeRow, error)
	// MarkReverted hides one file change from every list once it is undone. id
	// is the ID of a listed row.
	MarkReverted(ctx context.Context, id int64) error
	// DeleteRegenerateTail removes every stored message, action, file change and
	// turn_stats row after the last user message, keeping that user row and
	// everything before it. It is one transaction; the compact summary rules are
	// documented on store.DeleteRegenerateTail. Returns the removed row counts.
	DeleteRegenerateTail(ctx context.Context, profile, id string) (RegenerateCounts, error)
}

// UnknownOwnerStaleAfter is how old a session's activity must be before a
// startup cleanup closes it as abandoned when the row records no owner at all.
// Rows without an owner are created before the owner columns existed or by a
// process that could not identify itself; a live turn refreshes activity at
// least every 30 s, so 24 h is far beyond any live turn, idle window or
// heartbeat and a near-live row is never closed.
const UnknownOwnerStaleAfter = 24 * time.Hour

// cleanupTimeout bounds one startup cleanup: the entry point must never wait on
// a slow database before it can start.
const cleanupTimeout = 5 * time.Second

// UnknownOwnerLocalStaleAfter is the shorter threshold for a pre-owner row that
// this host can prove belongs to its own project: the same profile and the same
// working-directory root, with no other live Konsolai process on the host. Such
// a row can only be an abandoned session from before migration 0011 (a live
// turn heartbeats every 30 s), so a one-hour threshold is still conservative.
const UnknownOwnerLocalStaleAfter = time.Hour

// LocalContext identifies the pre-owner sessions this host may close early. An
// empty Profile or ProjectRoot keeps the conservative 24 h rule. The
// OtherKonsolaiLive seam exists for tests; nil probes the real /proc list.
type LocalContext struct {
	Profile           string
	ProjectRoot       string
	OtherKonsolaiLive func() bool
}

// localHistoryStore is the optional read/close pair both real backends
// implement for the local short-threshold cleanup.
type localHistoryStore interface {
	UnknownOwnerActiveSessions(ctx context.Context, profile string, before time.Time) ([]store.UnknownOwnerSession, error)
	CloseSessionsAborted(ctx context.Context, ids []string) (int64, error)
}

// CleanupDeadSessions is the one startup cleanup shared by the REPL, the
// one-shot turn and `konsolai web`. It closes only rows whose owner is proven
// dead (or whose owner is unknown and whose activity is conservatively old),
// logs one line when it closed something, and is best-effort: a store failure
// returns 0 and never stops the entry point. It never logs a DSN or a raw store
// error.
func CleanupDeadSessions(ctx context.Context, svc Service, owner store.Owner, logw io.Writer) int64 {
	return CleanupDeadSessionsWithLocal(ctx, svc, owner, LocalContext{}, logw)
}

// CleanupDeadSessionsWithLocal is CleanupDeadSessions plus the local
// short-threshold rule for rows created before migration 0011 on this host: when
// no other Konsolai process is alive here, an unknown-owner row of this
// profile whose working directory is under this project root is closed after
// UnknownOwnerLocalStaleAfter instead of UnknownOwnerStaleAfter. Everything
// else keeps the 24 h rule, and a live owner is never closed.
func CleanupDeadSessionsWithLocal(ctx context.Context, svc Service, owner store.Owner, local LocalContext, logw io.Writer) int64 {
	if svc == nil {
		return 0
	}
	if logw == nil {
		logw = os.Stderr
	}
	ctx, cancel := context.WithTimeout(ctx, cleanupTimeout)
	defer cancel()
	closed, err := svc.CloseDeadOwnedSessions(ctx, owner, UnknownOwnerStaleAfter)
	if err != nil {
		fmt.Fprintln(logw, "konsolai: session cleanup skipped: store error")
		return 0
	}
	if lsvc, ok := svc.(localHistoryStore); ok && local.Profile != "" && local.ProjectRoot != "" {
		otherLive := true
		if local.OtherKonsolaiLive != nil {
			otherLive = local.OtherKonsolaiLive()
		} else {
			otherLive = store.OtherKonsolaiProcessAlive()
		}
		if !otherLive {
			rows, rerr := lsvc.UnknownOwnerActiveSessions(ctx, local.Profile, time.Now().Add(-UnknownOwnerLocalStaleAfter))
			if rerr == nil {
				ids := make([]string, 0, len(rows))
				root := filepath.Clean(local.ProjectRoot)
				for _, row := range rows {
					cwd := filepath.Clean(row.CWD)
					if cwd == root || strings.HasPrefix(cwd, root+string(os.PathSeparator)) {
						ids = append(ids, row.ID)
					}
				}
				if len(ids) > 0 {
					if n, cerr := lsvc.CloseSessionsAborted(ctx, ids); cerr == nil {
						closed += n
					}
				}
			}
		}
	}
	if closed > 0 {
		fmt.Fprintf(logw, "konsolai: closed %d session(s) left active by a dead process\n", closed)
	}
	return closed
}
