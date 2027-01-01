package store

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/trace"
)

const (
	maxOutput     = 8 * 1024
	maxFullOutput = 256 * 1024
	maxBefore     = 1 << 20
)

// queryTimeout is the built-in query limit. Open stores the resolved value
// on Store; this name stays for callers that open a pool directly.
var queryTimeout = config.Builtin().StoreQueryTimeout()

type Store struct {
	pool           *pgxpool.Pool
	queryTimeout   time.Duration
	migrateTimeout time.Duration
	closed         bool
	// updatedFrom and updatedTo are the schema versions when opening it changed
	// the database of an older Konsolai.
	updatedFrom, updatedTo int

	// deadMu guards deadCursor, where a capped CloseDeadOwnedSessions pass
	// stopped (nil: start from the oldest row).
	deadMu     sync.Mutex
	deadCursor *deadCursor
}

// OpenOptions carries store deadlines. Zero values keep the built-in limits.
// SearchPath, when set, is a single schema name prepended to public on every
// connection. The schema must already exist.
type OpenOptions struct {
	QueryTimeout   time.Duration
	MigrateTimeout time.Duration
	SearchPath     string
}

// The per-session approval modes (R3). They mirror the sessions.approval_mode
// CHECK constraint added by migration 0013: "ask" asks every plan and per-action
// confirmation, "all_safe" lets interaction.Policy auto-answer the kinds it may
// auto-answer (the never-auto kinds still ask).
const (
	ApprovalModeAsk     = "ask"
	ApprovalModeAllSafe = "all_safe"
)

// ErrInvalidApprovalMode is an approval mode the schema CHECK would refuse.
var ErrInvalidApprovalMode = errors.New("store: invalid approval mode")

// ValidApprovalMode reports whether mode is one the session table stores.
func ValidApprovalMode(mode string) bool {
	return mode == ApprovalModeAsk || mode == ApprovalModeAllSafe
}

// approvalModeOrDefault keeps the column default for an empty mode and refuses
// an unknown one at the INSERT boundary.
func approvalModeOrDefault(mode string) string {
	if mode == "" {
		return ApprovalModeAsk
	}
	if !ValidApprovalMode(mode) {
		return ApprovalModeAsk
	}
	return mode
}

// The kinds of a session. A chat has no folder and no project.
const (
	KindCode = "code"
	KindChat = "chat"
)

type Session struct {
	ID             string
	Kind           string
	Profile        string
	ProjectID      *int64
	CWD            string
	Mode           string
	Model          string
	Title          string
	Status         string
	StartedAt      time.Time
	LastActivity   time.Time
	EndedAt        *time.Time
	CompactedUpto  *int
	CompactSummary string
	// ApprovalMode is the session's stored page approval mode ("ask" or
	// "all_safe", migration 0013). It is the default for a web turn of this
	// session whose body carries no explicit approval.
	ApprovalMode string
	// Owner fields identify the last process that worked on the row; an empty
	// host means the owner is unknown (a row created before migration 0011, or
	// by a process that could not identify itself).
	OwnerHost  string
	OwnerPID   int
	OwnerStart string
	// LastReason is the sanitized reason of the last failed turn (migration
	// 0017); it survives a restart and is cleared when a later turn finishes.
	LastReason string
	// TeamID is the team of the conversation (migration 0027), nil without one.
	TeamID *int64
}

type NewSession struct {
	// Kind is KindCode when empty.
	Kind      string
	Profile   string
	ProjectID *int64
	CWD       string
	Mode      string
	Model     string
	Title     string
	// ApprovalMode is the new session's page approval mode ("ask" or
	// "all_safe"). Empty keeps the column default "ask"; a web server passes
	// its process default so a new session inherits it until the page changes
	// it.
	ApprovalMode string
	// TeamID makes it a conversation with a team, 0 is none.
	TeamID int64
}

type Message struct {
	Seq           int
	Role          string
	Content       string
	ToolCalls     []byte
	ToolCallID    string
	TokenEstimate int
	CWD           string
	// Attachments describes the pictures of a user message.
	Attachments []pictures.Info
	// CreatedAt is the stored row time. It is set by the load functions and
	// ignored by AppendMessage (the column defaults to now()).
	CreatedAt time.Time
}

type ActionIn struct {
	SessionID    string
	Seq          int
	Tool         string
	Args         []byte
	Kind         string
	Decision     string
	RejectReason string
	IsError      bool
	Meta         string
	Duration     time.Duration
	StartedAt    time.Time
	ToolCallID   string
	Output       string
	FullOutput   string
	ExitCode     *int
	// Place is where a shell command ran: sealed, network or host, or "".
	Place string
}

type FileChangeIn struct {
	SessionID     string
	Seq           int
	Path          string
	ExistedBefore bool
	Before        []byte
	AfterHash     string
	Diff          string
}

type FileChangeRow struct {
	ID            int64
	SessionID     string
	Seq           int
	Path          string
	ExistedBefore bool
	BeforeContent []byte
	BeforeHash    string
	AfterHash     string
	Diff          string
	UndoBlocked   string
}

type Fact struct {
	ID     int64
	Fact   string
	Source string
	Scope  string
}

func Open(ctx context.Context, databaseURL string) (*Store, error) {
	return OpenWith(ctx, databaseURL, OpenOptions{})
}

func resolvedOpen(opt OpenOptions) (query, migrate time.Duration) {
	query = opt.QueryTimeout
	if query <= 0 {
		query = config.Builtin().StoreQueryTimeout()
	}
	migrate = opt.MigrateTimeout
	if migrate <= 0 {
		migrate = config.Builtin().StoreMigrateTimeout()
	}
	return query, migrate
}

func OpenWith(ctx context.Context, databaseURL string, opt OpenOptions) (*Store, error) {
	if err := validateSearchPath(opt.SearchPath); err != nil {
		return nil, err
	}
	query, migrate := resolvedOpen(opt)
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("store: parse config: %w", err)
	}
	if opt.SearchPath != "" {
		schema := opt.SearchPath
		cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, "SET search_path TO "+pgx.Identifier{schema}.Sanitize()+", public")
			return err
		}
	}
	cfg.ConnConfig.ConnectTimeout = query
	connectCtx, cancel := context.WithTimeout(ctx, query)
	pool, err := pgxpool.NewWithConfig(connectCtx, cfg)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("store: connect: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, query)
	err = pool.Ping(pingCtx)
	cancel()
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: ping: %w", err)
	}
	s := &Store{pool: pool, queryTimeout: query, migrateTimeout: migrate}
	if err := s.migrate(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	if err := s.VerifySchema(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

func validateSearchPath(schema string) error {
	if schema == "" {
		return nil
	}
	for i, r := range schema {
		letter := r >= 'a' && r <= 'z'
		digit := r >= '0' && r <= '9'
		if i == 0 && !letter {
			return fmt.Errorf("store: search path: %s", schema)
		}
		if !letter && !digit && r != '_' {
			return fmt.Errorf("store: search path: %s", schema)
		}
	}
	return nil
}

func (s *Store) Close() {
	if s == nil {
		return
	}
	s.closed = true
	if s.pool != nil {
		s.pool.Close()
		s.pool = nil
	}
}

// storeWriteError traces one failed database write with the table, the
// operation and the error class, through the single redaction function.
func storeWriteError(table, op string, err error) {
	if err == nil {
		return
	}
	class := "store"
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "closed"):
		class = "closed"
	case strings.Contains(msg, "context canceled"), strings.Contains(msg, "deadline"), strings.Contains(msg, "timeout"):
		class = "timeout"
	case strings.Contains(msg, "23505"), strings.Contains(msg, "unique"):
		class = "unique"
	case strings.Contains(msg, "23503"), strings.Contains(msg, "foreign key"):
		class = "foreign-key"
	case strings.Contains(msg, "23514"), strings.Contains(msg, "check constraint"):
		class = "constraint"
	case strings.Contains(msg, "json"):
		class = "json"
	}
	trace.Error("store", "write error", "table", table, "op", op, "error_class", class, "error", err)
}

// RequiredColumns maps each table to the columns this code reads. The startup
// schema check verifies them after migrations so a partially upgraded database
// fails loudly instead of disabling the store at runtime.
var RequiredColumns = map[string][]string{
	"actions":     {"started_at", "tool_call_id", "exit_code"},
	"agent_runs":  {"turn_id", "parent_action_id", "transcript", "name", "effort"},
	"agent_tasks": {"turn_id", "task_key", "title", "brief", "targets", "depends_on", "agent_run_id", "updated_at"},
	"llm_calls":   {"started_at", "duration_ms", "rate_limits", "cached_tokens", "agent", "shared_tokens"},
	"sessions":    {"owner_host", "owner_pid", "owner_start", "approval_mode", "last_reason", "kind", "shared_project_id", "team_id"},
	"messages":    {"cwd"},
	"turn_stats":  {"reasoning_tokens"},

	"shared_projects": {"profile", "name", "folder", "rules", "remote_hosts", "notes"},
	"shared_files":    {"project_id", "name", "kind", "content", "size", "sha256"},
	"teams":           {"profile", "project_id", "general", "to_general", "name", "card", "updated_at"},
	"team_runs":       {"session_id", "turn_id", "status", "state", "report", "started_at", "ended_at"},
}

// SchemaError names one missing column and the migration that adds it.
type SchemaError struct {
	Table  string
	Column string
	Fix    string
}

func (e *SchemaError) Error() string {
	return fmt.Sprintf("store: schema is missing %s.%s; fix: apply internal/store/migrations/%s and restart", e.Table, e.Column, e.Fix)
}

func schemaFix(table, column string) string {
	switch {
	case table == "actions" && (column == "started_at" || column == "tool_call_id"):
		return "0016_action_started_at.sql"
	case (table == "actions" && column == "exit_code") || (table == "sessions" && column == "last_reason"):
		return "0017_action_exit_and_turn_reason.sql"
	case table == "llm_calls" && column == "rate_limits":
		return "0019_llm_call_rate_limits.sql"
	case table == "llm_calls" && column == "cached_tokens":
		return "0020_llm_call_cached_tokens.sql"
	case table == "agent_tasks", table == "llm_calls" && column == "agent",
		table == "agent_runs" && (column == "name" || column == "effort"):
		return "0021_agent_tasks.sql"
	case table == "teams", table == "team_runs", column == "team_id":
		return "0027_teams.sql"
	case table == "shared_projects" && column == "notes":
		return "0026_project_notes.sql"
	case table == "shared_projects", table == "shared_files", column == "shared_project_id", column == "shared_tokens":
		return "0025_shared_projects.sql"
	case table == "llm_calls":
		return "0014_trajectory_detail.sql"
	case table == "agent_runs":
		return "0018_agent_runs.sql"
	case table == "sessions" && strings.HasPrefix(column, "owner_"):
		return "0011_session_owner.sql"
	case table == "sessions" && column == "approval_mode":
		return "0013_session_approval_mode.sql"
	case table == "sessions" && column == "kind":
		return "0024_session_kind.sql"
	case table == "messages" && column == "cwd":
		return "0003_message_cwd.sql"
	case table == "turn_stats" && column == "reasoning_tokens":
		return "0009_reasoning_tokens.sql"
	}
	return "<the migration that adds " + table + "." + column + ">"
}

// VerifySchema checks every RequiredColumns entry against the live schema.
func (s *Store) VerifySchema(ctx context.Context) error {
	if s == nil || s.pool == nil {
		return errors.New("store: closed")
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	for table, columns := range RequiredColumns {
		for _, column := range columns {
			var present bool
			if err := s.pool.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1 FROM information_schema.columns
					WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2
				)`, table, column).Scan(&present); err != nil {
				trace.Error("store", "schema check failed", "table", table, "column", column, "error", err)
				return fmt.Errorf("store: schema check %s.%s: %w", table, column, err)
			}
			if !present {
				schemaErr := &SchemaError{Table: table, Column: column, Fix: schemaFix(table, column)}
				trace.Error("store", "schema check missing column", "table", table, "column", column, "fix", schemaErr.Fix)
				return schemaErr
			}
		}
	}
	return nil
}

// closedError reports why a closed store cannot serve a query.
func (s *Store) closedError() error {
	if s == nil {
		return errors.New("store: closed")
	}
	if s.closed || s.pool == nil {
		return errors.New("store: closed")
	}
	return nil
}

func (s *Store) UpsertProject(ctx context.Context, root string, kinds, commands []string) (int64, error) {
	if kinds == nil {
		kinds = []string{}
	}
	if commands == nil {
		commands = []string{}
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO projects (root, kinds, commands, last_seen)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (root) DO UPDATE
		SET kinds = EXCLUDED.kinds, commands = EXCLUDED.commands, last_seen = now()
		RETURNING id`, root, kinds, commands).Scan(&id)
	if err != nil {
		storeWriteError("projects", "upsert", err)
		return 0, fmt.Errorf("store: upsert project: %w", err)
	}
	return id, nil
}

func (s *Store) FindResumableSession(ctx context.Context, profile string, projectID *int64, cwd, mode string, idle time.Duration) (Session, bool, error) {
	_ = mode
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	mins := int(idle / time.Minute)
	if mins < 1 {
		mins = 1
	}
	var sess Session
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, profile, project_id, cwd, mode, model, title, status,
		       started_at, last_activity_at, ended_at, COALESCE(approval_mode, 'ask')
		FROM sessions
		WHERE profile = $1
		  AND team_id IS NULL
		  AND status IN ('active', 'finished', 'failed')
		  AND NOT closed
		  AND last_activity_at >= now() - make_interval(mins => $2)
		  AND (
		    ($3::bigint IS NOT NULL AND project_id = $3)
		    OR ($3::bigint IS NULL AND cwd = $4)
		  )
		ORDER BY last_activity_at DESC
		LIMIT 1`, profile, mins, projectID, cwd).Scan(
		&sess.ID, &sess.Profile, &sess.ProjectID, &sess.CWD, &sess.Mode, &sess.Model, &sess.Title, &sess.Status,
		&sess.StartedAt, &sess.LastActivity, &sess.EndedAt, &sess.ApprovalMode)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, false, nil
	}
	if err != nil {
		return Session{}, false, fmt.Errorf("store: find session: %w", err)
	}
	return sess, true, nil
}

type RecentSession struct {
	ID              string
	Title           string
	LastUserMessage string
	Age             time.Duration
}

func (s *Store) RecentSessions(ctx context.Context, profile string, projectID *int64, cwd string, idle time.Duration, limit int) ([]RecentSession, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	mins := int(idle / time.Minute)
	if mins < 1 {
		mins = 1
	}
	if limit < 1 {
		limit = 3
	}
	rows, err := s.pool.Query(ctx, `
		SELECT s.id::text, s.title, s.last_activity_at,
		       COALESCE((
		         SELECT m.content FROM messages m
		         WHERE m.session_id = s.id AND m.role = 'user'
		         ORDER BY m.seq DESC LIMIT 1
		       ), '')
		FROM sessions s
		WHERE s.profile = $1
		  AND s.team_id IS NULL
		  AND s.status IN ('active', 'finished', 'failed')
		  AND NOT s.closed
		  AND s.last_activity_at >= now() - make_interval(mins => $2)
		  AND (
		    ($3::bigint IS NOT NULL AND s.project_id = $3)
		    OR ($3::bigint IS NULL AND s.cwd = $4)
		  )
		ORDER BY s.last_activity_at DESC
		LIMIT $5`, profile, mins, projectID, cwd, limit)
	if err != nil {
		return nil, fmt.Errorf("store: recent sessions: %w", err)
	}
	defer rows.Close()
	var out []RecentSession
	now := time.Now()
	for rows.Next() {
		var r RecentSession
		var lastAt time.Time
		if err := rows.Scan(&r.ID, &r.Title, &lastAt, &r.LastUserMessage); err != nil {
			return nil, fmt.Errorf("store: scan recent session: %w", err)
		}
		r.Age = now.Sub(lastAt)
		if r.Age < 0 {
			r.Age = 0
		}
		r.LastUserMessage = cutRunes(r.LastUserMessage, 120)
		out = append(out, r)
	}
	return out, rows.Err()
}

func cutRunes(s string, n int) string {
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func (s *Store) CreateSession(ctx context.Context, ns NewSession) (string, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO sessions (profile, project_id, cwd, mode, model, title, status, approval_mode, kind, team_id)
		VALUES ($1, $2, $3, $4, $5, $6, 'active', $7, $8, NULLIF($9::bigint, 0))
		RETURNING id::text`,
		ns.Profile, ns.ProjectID, ns.CWD, ns.Mode, ns.Model, redact.String(ns.Title), approvalModeOrDefault(ns.ApprovalMode),
		cmp.Or(ns.Kind, KindCode), ns.TeamID).Scan(&id)
	if err != nil {
		storeWriteError("sessions", "create", err)
		return "", fmt.Errorf("store: create session: %w", err)
	}
	return id, nil
}

// SetSessionApprovalMode writes one session's page approval mode (R3). No other
// column changes, so a mode change never reorders the session list. An unknown
// mode is refused before the database; a missing id returns ErrSessionNotFound.
func (s *Store) SetSessionApprovalMode(ctx context.Context, id, mode string) error {
	if !ValidApprovalMode(mode) {
		return ErrInvalidApprovalMode
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	tag, err := s.pool.Exec(ctx, `UPDATE sessions SET approval_mode = $2 WHERE id = $1::uuid`, id, mode)
	if isInvalidUUID(err) {
		return ErrSessionNotFound
	}
	if err != nil {
		return fmt.Errorf("store: set session approval mode: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrSessionNotFound
	}
	return nil
}

// UpdateSessionRoute writes the routed intent, serving model and project onto an
// existing session row. The web frontend creates the row before the intent is
// known, so the turn fills these in once the router has decided.
func (s *Store) UpdateSessionRoute(ctx context.Context, id, mode, model string, projectID *int64) error {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions
		SET mode = $2, model = $3, project_id = COALESCE($4, project_id), last_activity_at = now()
		WHERE id = $1::uuid`,
		id, mode, model, projectID)
	if err != nil {
		storeWriteError("sessions", "route", err)
		storeWriteError("sessions", "route", err)
		return fmt.Errorf("store: update session route: %w", err)
	}
	return nil
}

func (s *Store) TouchSession(ctx context.Context, id string) error {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET last_activity_at = now() WHERE id = $1::uuid`, id)
	if err != nil {
		storeWriteError("sessions", "touch", err)
		storeWriteError("sessions", "touch", err)
		return fmt.Errorf("store: touch session: %w", err)
	}
	return nil
}

func (s *Store) EndSession(ctx context.Context, id, status string) error {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions SET status = $2, ended_at = now(), last_activity_at = now()
		WHERE id = $1::uuid`, id, status)
	if err != nil {
		storeWriteError("sessions", "end", err)
		return fmt.Errorf("store: end session: %w", err)
	}
	return nil
}

func (s *Store) NextSeq(ctx context.Context, sessionID string) (int, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	var seq int
	err := s.pool.QueryRow(ctx, `
		SELECT GREATEST(
			COALESCE((SELECT MAX(seq) FROM messages WHERE session_id = $1::uuid), 0),
			COALESCE((SELECT MAX(seq) FROM actions WHERE session_id = $1::uuid), 0),
			COALESCE((SELECT MAX(seq) FROM file_changes WHERE session_id = $1::uuid), 0)
		) + 1`, sessionID).Scan(&seq)
	if err != nil {
		return 0, fmt.Errorf("store: next seq: %w", err)
	}
	return seq, nil
}

func (s *Store) AppendMessage(ctx context.Context, sessionID string, seq int, m Message) error {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	m = MaskMessage(m)
	var toolCallID *string
	if m.ToolCallID != "" {
		toolCallID = &m.ToolCallID
	}
	var attachments []byte
	if len(m.Attachments) > 0 {
		var err error
		if attachments, err = json.Marshal(m.Attachments); err != nil {
			return fmt.Errorf("store: append message: attachments: %w", err)
		}
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO messages (session_id, seq, role, content, tool_calls, tool_call_id, token_estimate, cwd, attachments)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9)`,
		sessionID, seq, m.Role, m.Content, nullableJSON(m.ToolCalls), toolCallID, m.TokenEstimate, m.CWD, attachments)
	if err != nil {
		storeWriteError("messages", "append", err)
		return fmt.Errorf("store: append message: %w", err)
	}
	return nil
}

func (s *Store) SessionByID(ctx context.Context, id string) (Session, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	var sess Session
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, profile, project_id, cwd, mode, model, title, status,
		       started_at, last_activity_at, ended_at, compacted_upto, COALESCE(compact_summary, ''),
		       COALESCE(approval_mode, 'ask'), owner_host, owner_pid, owner_start, COALESCE(last_reason, ''), kind, team_id
		FROM sessions WHERE id = $1::uuid`, id).Scan(
		&sess.ID, &sess.Profile, &sess.ProjectID, &sess.CWD, &sess.Mode, &sess.Model, &sess.Title, &sess.Status,
		&sess.StartedAt, &sess.LastActivity, &sess.EndedAt, &sess.CompactedUpto, &sess.CompactSummary,
		&sess.ApprovalMode, &sess.OwnerHost, &sess.OwnerPID, &sess.OwnerStart, &sess.LastReason, &sess.Kind, &sess.TeamID)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return Session{}, fmt.Errorf("store: session by id: %w: %w", ErrSessionNotFound, err)
	}
	if err != nil {
		return Session{}, fmt.Errorf("store: session by id: %w", err)
	}
	return sess, nil
}

// SetSessionLastReason stores the sanitized reason of the session's last failed
// turn (migration 0017), with secrets masked; an empty reason clears it.
func (s *Store) SetSessionLastReason(ctx context.Context, id, reason string) error {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET last_reason = $2 WHERE id = $1::uuid`, id, redact.String(reason))
	if err != nil {
		storeWriteError("sessions", "last_reason", err)
		return fmt.Errorf("store: set session last reason: %w", err)
	}
	return nil
}

func (s *Store) SetCompact(ctx context.Context, id string, upto int, summary string) error {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions SET compacted_upto = $2, compact_summary = $3, last_activity_at = now()
		WHERE id = $1::uuid`, id, upto, summary)
	if err != nil {
		storeWriteError("sessions", "compact", err)
		return fmt.Errorf("store: set compact: %w", err)
	}
	return nil
}

func (s *Store) LoadMessages(ctx context.Context, sessionID string) ([]Message, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT seq, role, content, tool_calls, COALESCE(tool_call_id, ''), token_estimate, COALESCE(cwd, ''), created_at, attachments
		FROM messages WHERE session_id = $1::uuid ORDER BY seq`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: load messages: %w", err)
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.Seq, &m.Role, &m.Content, &m.ToolCalls, &m.ToolCallID, &m.TokenEstimate, &m.CWD, &m.CreatedAt, &m.Attachments); err != nil {
			return nil, fmt.Errorf("store: scan message: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// LoadMessagesPage loads one bounded page of a session's messages, oldest→newest
// inside the page. A positive beforeSeq returns only messages older than that
// seq (the cursor boundary); hasMore reports whether older messages remain. The
// query reads at most limit+1 rows, so the page is bounded on the database side
// too.
func (s *Store) LoadMessagesPage(ctx context.Context, sessionID string, limit, beforeSeq int) ([]Message, bool, error) {
	if limit < 1 {
		return nil, false, fmt.Errorf("store: load messages page: limit must be positive")
	}
	if beforeSeq < 0 {
		beforeSeq = 0
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT seq, role, content, tool_calls, COALESCE(tool_call_id, ''), token_estimate, COALESCE(cwd, ''), created_at, attachments
		FROM messages
		WHERE session_id = $1::uuid AND ($3 = 0 OR seq < $3)
		ORDER BY seq DESC
		LIMIT $2 + 1`, sessionID, limit, beforeSeq)
	if err != nil {
		return nil, false, fmt.Errorf("store: load messages page: %w", err)
	}
	defer rows.Close()
	var desc []Message
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.Seq, &m.Role, &m.Content, &m.ToolCalls, &m.ToolCallID, &m.TokenEstimate, &m.CWD, &m.CreatedAt, &m.Attachments); err != nil {
			return nil, false, fmt.Errorf("store: scan message: %w", err)
		}
		desc = append(desc, m)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("store: load messages page: %w", err)
	}
	more := len(desc) > limit
	if more {
		desc = desc[:limit]
	}
	out := make([]Message, len(desc))
	for i, m := range desc {
		out[len(desc)-1-i] = m
	}
	return out, more, nil
}

// ListActionsPage loads the newest bounded page of a session's actions,
// oldest→newest inside the page. The rows of questions, of the user's
// choice and of the known project are not among them, so they take no place on
// the page.
func (s *Store) ListActionsPage(ctx context.Context, sessionID string, limit int) ([]ActionRow, bool, error) {
	if limit < 1 {
		return nil, false, fmt.Errorf("store: list actions page: limit must be positive")
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT seq, tool, args, kind, COALESCE(decision, 'auto'), COALESCE(reject_reason, ''), is_error,
		       output, meta, duration_ms, started_at, COALESCE(tool_call_id, ''), exit_code
		FROM actions WHERE session_id = $1::uuid AND tool NOT IN ('`+QuestionTool+`', '`+ChoiceTool+`', '`+KnownTool+`')
		ORDER BY seq DESC
		LIMIT $2 + 1`, sessionID, limit)
	if err != nil {
		return nil, false, fmt.Errorf("store: list actions page: %w", err)
	}
	defer rows.Close()
	var desc []ActionRow
	for rows.Next() {
		var a ActionRow
		var meta string
		var started *time.Time
		var columnExit *int
		if err := rows.Scan(&a.Seq, &a.Tool, &a.Args, &a.Kind, &a.Decision, &a.RejectReason, &a.IsError,
			&a.Output, &meta, &a.DurationMS, &started, &a.ToolCallID, &columnExit); err != nil {
			return nil, false, fmt.Errorf("store: scan action: %w", err)
		}
		meta, a.Place = splitActionPlace(meta)
		a.Meta, a.StartedAt = splitLegacyActionStarted(meta)
		a.Meta, a.ExitCode = splitLegacyActionExitCode(a.Meta)
		if columnExit != nil {
			a.ExitCode = columnExit
		}
		if started != nil {
			a.StartedAt = started
		}
		desc = append(desc, a)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("store: list actions page: %w", err)
	}
	more := len(desc) > limit
	if more {
		desc = desc[:limit]
	}
	out := make([]ActionRow, len(desc))
	for i, a := range desc {
		out[len(desc)-1-i] = a
	}
	return out, more, nil
}

// ListFileChangesPage loads the newest bounded page of a session's file
// changes, oldest→newest inside the page.
func (s *Store) ListFileChangesPage(ctx context.Context, sessionID string, limit int) ([]FileChangeRow, bool, error) {
	if limit < 1 {
		return nil, false, fmt.Errorf("store: list file changes page: limit must be positive")
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT id, session_id::text, seq, path, existed_before, COALESCE(before_content, ''::bytea),
		       COALESCE(before_hash, ''), after_hash, diff, COALESCE(undo_blocked, '')
		FROM file_changes
		WHERE session_id = $1::uuid AND reverted_at IS NULL
		ORDER BY seq DESC
		LIMIT $2 + 1`, sessionID, limit)
	if err != nil {
		return nil, false, fmt.Errorf("store: list file changes page: %w", err)
	}
	defer rows.Close()
	var desc []FileChangeRow
	for rows.Next() {
		var c FileChangeRow
		if err := rows.Scan(&c.ID, &c.SessionID, &c.Seq, &c.Path, &c.ExistedBefore, &c.BeforeContent, &c.BeforeHash, &c.AfterHash, &c.Diff, &c.UndoBlocked); err != nil {
			return nil, false, fmt.Errorf("store: scan file change: %w", err)
		}
		desc = append(desc, c)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("store: list file changes page: %w", err)
	}
	more := len(desc) > limit
	if more {
		desc = desc[:limit]
	}
	out := make([]FileChangeRow, len(desc))
	for i, c := range desc {
		out[len(desc)-1-i] = c
	}
	return out, more, nil
}

func (s *Store) RecordAction(ctx context.Context, a ActionIn) error {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	row, full, err := MaskAction(a)
	if err != nil {
		storeWriteError("actions", "insert", err)
		return err
	}
	var reason, toolCallID *string
	if row.RejectReason != "" {
		reason = &row.RejectReason
	}
	if row.ToolCallID != "" {
		toolCallID = &row.ToolCallID
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO actions (session_id, seq, tool, args, kind, decision, reject_reason, is_error, meta, duration_ms, output, full_output, started_at, tool_call_id, exit_code)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
		a.SessionID, row.Seq, row.Tool, row.Args, row.Kind, row.Decision, reason, row.IsError, joinActionPlace(row.Meta, row.Place), row.DurationMS, row.Output, full, row.StartedAt, toolCallID, row.ExitCode)
	if err != nil {
		storeWriteError("actions", "insert", err)
		return fmt.Errorf("store: record action: %w", err)
	}
	return nil
}

func (s *Store) RecordFileChange(ctx context.Context, c FileChangeIn) error {
	row := MaskFileChange(c)
	var beforeHash, blocked *string
	if row.BeforeHash != "" {
		beforeHash = &row.BeforeHash
	}
	if row.UndoBlocked != "" {
		blocked = &row.UndoBlocked
	}
	// The query timeout starts after the redaction above: masking a large diff
	// is CPU work, not database time.
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, `
		INSERT INTO file_changes (session_id, seq, path, existed_before, before_content, before_hash, after_hash, diff, undo_blocked)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9)`,
		row.SessionID, row.Seq, row.Path, row.ExistedBefore, row.BeforeContent, beforeHash, row.AfterHash, row.Diff, blocked)
	if err != nil {
		storeWriteError("file_changes", "insert", err)
		return fmt.Errorf("store: record file change: %w", err)
	}
	return nil
}

func (s *Store) UndoCandidates(ctx context.Context, projectID *int64, cwd string) ([]FileChangeRow, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT f.id, f.session_id::text, f.seq, f.path, f.existed_before, f.before_content,
		       COALESCE(f.before_hash, ''), f.after_hash, f.diff, COALESCE(f.undo_blocked, '')
		FROM file_changes f
		WHERE f.reverted_at IS NULL
		  AND f.session_id = (
		    SELECT s.id FROM sessions s
		    WHERE (
		      ($1::bigint IS NOT NULL AND s.project_id = $1)
		      OR ($1::bigint IS NULL AND s.cwd = $2)
		    )
		    AND EXISTS (
		      SELECT 1 FROM file_changes x
		      WHERE x.session_id = s.id AND x.reverted_at IS NULL
		    )
		    ORDER BY s.last_activity_at DESC
		    LIMIT 1
		  )
		ORDER BY f.seq DESC`, projectID, cwd)
	if err != nil {
		return nil, fmt.Errorf("store: undo candidates: %w", err)
	}
	defer rows.Close()
	var out []FileChangeRow
	for rows.Next() {
		var r FileChangeRow
		if err := rows.Scan(&r.ID, &r.SessionID, &r.Seq, &r.Path, &r.ExistedBefore, &r.BeforeContent, &r.BeforeHash, &r.AfterHash, &r.Diff, &r.UndoBlocked); err != nil {
			return nil, fmt.Errorf("store: scan file change: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) MarkReverted(ctx context.Context, id int64) error {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, `UPDATE file_changes SET reverted_at = now() WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("store: mark reverted: %w", err)
	}
	return nil
}

func (s *Store) ListSessions(ctx context.Context, profile string, limit int) ([]Session, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, profile, project_id, cwd, mode, model, title, status,
		       started_at, last_activity_at, ended_at, COALESCE(approval_mode, 'ask'), COALESCE(last_reason, ''), kind
		FROM sessions WHERE profile = $1
		ORDER BY last_activity_at DESC
		LIMIT $2`, profile, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list sessions: %w", err)
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var sess Session
		if err := rows.Scan(&sess.ID, &sess.Profile, &sess.ProjectID, &sess.CWD, &sess.Mode, &sess.Model, &sess.Title, &sess.Status,
			&sess.StartedAt, &sess.LastActivity, &sess.EndedAt, &sess.ApprovalMode, &sess.LastReason, &sess.Kind); err != nil {
			return nil, fmt.Errorf("store: scan session: %w", err)
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

func (s *Store) AddUserFact(ctx context.Context, profile, fact, source string) (int64, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO user_facts (profile, fact, source)
		VALUES ($1, $2, $3)
		ON CONFLICT (profile, fact) DO UPDATE SET source = EXCLUDED.source
		RETURNING id`, profile, redact.String(fact), source).Scan(&id)
	if err != nil {
		storeWriteError("facts", "add_user", err)
		return 0, fmt.Errorf("store: add user fact: %w", err)
	}
	return id, nil
}

func (s *Store) AddProjectFact(ctx context.Context, projectID int64, fact string, sourceSession *string) (int64, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO project_facts (project_id, fact, source_session)
		VALUES ($1, $2, $3::uuid)
		ON CONFLICT (project_id, fact) DO UPDATE SET fact = EXCLUDED.fact
		RETURNING id`, projectID, redact.String(fact), sourceSession).Scan(&id)
	if err != nil {
		storeWriteError("facts", "add_project", err)
		return 0, fmt.Errorf("store: add project fact: %w", err)
	}
	return id, nil
}

func (s *Store) ListFacts(ctx context.Context, profile string, projectID *int64) (user, project []Fact, err error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT id, fact, source FROM user_facts WHERE profile = $1 ORDER BY id`, profile)
	if err != nil {
		return nil, nil, fmt.Errorf("store: list user facts: %w", err)
	}
	for rows.Next() {
		var f Fact
		if err := rows.Scan(&f.ID, &f.Fact, &f.Source); err != nil {
			rows.Close()
			return nil, nil, fmt.Errorf("store: scan user fact: %w", err)
		}
		f.Scope = "user"
		user = append(user, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if projectID == nil {
		return user, nil, nil
	}
	rows, err = s.pool.Query(ctx, `
		SELECT id, fact, 'explicit' FROM project_facts WHERE project_id = $1 ORDER BY id`, *projectID)
	if err != nil {
		return nil, nil, fmt.Errorf("store: list project facts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var f Fact
		if err := rows.Scan(&f.ID, &f.Fact, &f.Source); err != nil {
			return nil, nil, fmt.Errorf("store: scan project fact: %w", err)
		}
		f.Scope = "project"
		project = append(project, f)
	}
	return user, project, rows.Err()
}

func (s *Store) DeleteFact(ctx context.Context, scope string, id int64) error {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	var q string
	switch scope {
	case "user":
		q = `DELETE FROM user_facts WHERE id = $1`
	case "project":
		q = `DELETE FROM project_facts WHERE id = $1`
	default:
		return fmt.Errorf("store: delete fact: unknown scope %q", scope)
	}
	tag, err := s.pool.Exec(ctx, q, id)
	if err != nil {
		storeWriteError("facts", "delete", err)
		return fmt.Errorf("store: delete fact: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("store: delete fact: id %d not found", id)
	}
	return nil
}

func (s *Store) GetWebCache(ctx context.Context, url string) (title, text string, ok bool, err error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	err = s.pool.QueryRow(ctx, `
		SELECT title, text FROM web_cache WHERE url = $1 AND expires_at > now()`, url).Scan(&title, &text)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("store: get web cache: %w", err)
	}
	return title, text, true, nil
}

func (s *Store) PutWebCache(ctx context.Context, url, title, text string, ttl time.Duration) error {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	secs := int(ttl / time.Second)
	if secs < 1 {
		secs = 1
	}
	title = redact.String(title)
	text = redact.String(text)
	sum := sha256Hex([]byte(text))
	_, err := s.pool.Exec(ctx, `
		INSERT INTO web_cache (url, title, text, content_hash, fetched_at, expires_at)
		VALUES ($1, $2, $3, $4, now(), now() + make_interval(secs => $5))
		ON CONFLICT (url) DO UPDATE SET
			title = EXCLUDED.title,
			text = EXCLUDED.text,
			content_hash = EXCLUDED.content_hash,
			fetched_at = EXCLUDED.fetched_at,
			expires_at = EXCLUDED.expires_at`, url, title, text, sum, secs)
	if err != nil {
		storeWriteError("web_cache", "put", err)
		return fmt.Errorf("store: put web cache: %w", err)
	}
	return nil
}

func (s *Store) PruneIfDue(ctx context.Context, retentionDays int) error {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	var last string
	err := s.pool.QueryRow(ctx, `SELECT value FROM meta WHERE key = 'last_prune'`).Scan(&last)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("store: last prune: %w", err)
	}
	if last != "" {
		t, perr := time.Parse(time.RFC3339Nano, last)
		if perr != nil {
			t, perr = time.Parse(time.RFC3339, last)
		}
		if perr == nil && time.Since(t) < 24*time.Hour {
			return nil
		}
	}
	if retentionDays < 1 {
		retentionDays = 90
	}
	var pruned []string
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			DELETE FROM sessions WHERE last_activity_at < now() - make_interval(days => $1)
			RETURNING id::text`, retentionDays)
		if err == nil {
			pruned, err = pgx.CollectRows(rows, pgx.RowTo[string])
		}
		if err != nil {
			return fmt.Errorf("store: prune sessions: %w", err)
		}
		return pruneChunks(ctx, tx, retentionDays)
	}); err != nil {
		return err
	}
	deletePictures(pruned...)
	if _, err := s.pool.Exec(ctx, `DELETE FROM web_cache WHERE expires_at < now()`); err != nil {
		return fmt.Errorf("store: prune web cache: %w", err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.pool.Exec(ctx, `
		INSERT INTO meta (key, value) VALUES ('last_prune', $1)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, now)
	if err != nil {
		return fmt.Errorf("store: record prune: %w", err)
	}
	return nil
}

// ListedSession is one row of the numbered session list.
type ListedSession struct {
	Session
	FirstUser string
	Intent    string
}

// Here reports whether sess belongs to the current project, or to cwd when
// there is no project.
func Here(projectID *int64, cwd string, sess Session) bool {
	if projectID != nil {
		return sess.ProjectID != nil && *sess.ProjectID == *projectID
	}
	return sess.CWD == cwd && sess.Kind != KindChat
}

// NumberedSessions is the list for /history, /resume, /show, /diff and the
// welcome RECENT panel. Sessions of the current project (or cwd, when there
// is no project) come first, then every other open session, newest first
// inside each group. hereOnly keeps the current project. The conversations of
// teams are not in it, see TeamSessions.
func (s *Store) NumberedSessions(ctx context.Context, profile string, projectID *int64, cwd string, limit int, hereOnly bool) ([]ListedSession, error) {
	return s.listSessions(ctx, profile, "", projectID, cwd, limit, hereOnly)
}

// SessionsOfKind is NumberedSessions for the sessions of one kind, outside any
// project.
func (s *Store) SessionsOfKind(ctx context.Context, profile, kind, cwd string, limit int) ([]ListedSession, error) {
	return s.listSessions(ctx, profile, kind, nil, cwd, limit, false)
}

// listSessions lists the sessions of one kind, or of both when kind is "".
func (s *Store) listSessions(ctx context.Context, profile, kind string, projectID *int64, cwd string, limit int, hereOnly bool) ([]ListedSession, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("store: list sessions: no pool")
	}
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	if limit < 1 {
		limit = 10
	}
	rows, err := s.pool.Query(ctx, `
		SELECT s.id::text, s.profile, s.project_id, s.cwd, s.mode, s.model, s.title, s.status,
		       s.started_at, s.last_activity_at, s.ended_at, COALESCE(s.approval_mode, 'ask'), COALESCE(s.last_reason, ''), s.kind,
		       COALESCE((
		         SELECT m.content FROM messages m
		         WHERE m.session_id = s.id AND m.role = 'user'
		         ORDER BY m.seq ASC
		         LIMIT 1
		       ), ''),
		       COALESCE((
		         SELECT t.intent FROM turn_stats t
		         WHERE t.session_id = s.id
		         ORDER BY t.created_at DESC, t.id DESC
		         LIMIT 1
		       ), s.mode)
		FROM sessions s
		WHERE s.profile = $1
		  AND s.team_id IS NULL
		  AND NOT s.closed
		  AND ($6 = '' OR s.kind = $6)
		  AND (
		    NOT $4::bool
		    OR ($2::bigint IS NOT NULL AND s.project_id = $2)
		    OR ($2::bigint IS NULL AND s.cwd = $3)
		  )
		ORDER BY (
		  CASE
		    WHEN $2::bigint IS NOT NULL AND s.project_id = $2 THEN 0
		    WHEN $2::bigint IS NULL AND s.cwd = $3 THEN 0
		    ELSE 1
		  END
		), s.last_activity_at DESC
		LIMIT $5`, profile, projectID, cwd, hereOnly, limit, kind)
	if err != nil {
		return nil, fmt.Errorf("store: list sessions: %w", err)
	}
	defer rows.Close()
	var out []ListedSession
	for rows.Next() {
		var row ListedSession
		if err := rows.Scan(&row.ID, &row.Profile, &row.ProjectID, &row.CWD, &row.Mode, &row.Model, &row.Title, &row.Status,
			&row.StartedAt, &row.LastActivity, &row.EndedAt, &row.Session.ApprovalMode, &row.Session.LastReason, &row.Kind, &row.FirstUser, &row.Intent); err != nil {
			return nil, fmt.Errorf("store: scan list session: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list sessions: %w", err)
	}
	return out, nil
}

func (s *Store) HistorySessions(ctx context.Context, profile string, projectID *int64, cwd string, limit int) ([]Session, error) {
	rows, err := s.NumberedSessions(ctx, profile, projectID, cwd, limit, true)
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, row := range rows {
		out = append(out, row.Session)
	}
	return out, nil
}

func (s *Store) CloseSessions(ctx context.Context, profile string, projectID *int64, cwd string) (int64, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	tag, err := s.pool.Exec(ctx, `
		UPDATE sessions SET closed = true
		WHERE profile = $1
		  AND team_id IS NULL
		  AND NOT closed
		  AND (
		    ($2::bigint IS NOT NULL AND project_id = $2)
		    OR ($2::bigint IS NULL AND cwd = $3)
		  )`, profile, projectID, cwd)
	if err != nil {
		storeWriteError("sessions", "close", err)
		return 0, fmt.Errorf("store: close sessions: %w", err)
	}
	return tag.RowsAffected(), nil
}

func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	var v int
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&v)
	if err != nil {
		return 0, fmt.Errorf("store: schema version: %w", err)
	}
	return v, nil
}

type ActionRow struct {
	Seq  int
	Tool string
	Args []byte
	Kind string
	// Decision is the stored approval decision: approved, approved_all, auto,
	// rejected, gate_blocked or invalid. The page derives blocked/denied from it.
	Decision string
	// RejectReason is the recorded refusal reason (empty when the action was not
	// refused by the user).
	RejectReason string
	// IsError is the stored failure flag of the action.
	IsError    bool
	Output     string
	StartedAt  *time.Time
	DurationMS int64
	ToolCallID string
	// ExitCode is the shell exit status when the action recorded one (nil for
	// old rows and non-process tools).
	ExitCode *int
	// Meta is the stored metadata with the legacy WEB-29 start marker removed;
	// no API payload exposes it (it exists for audits and tests).
	Meta string
	// Place is where a shell command ran: sealed, network or host. It is empty
	// when that was not recorded, as in old rows.
	Place string
}

// actionPlaceMarker carries the place at the end of the actions.meta column, so
// that it needs no column of its own.
const actionPlaceMarker = "\n__konsolai_place="

// joinActionPlace returns the meta to store. A marker in the meta itself is
// text of a command and says nothing.
func joinActionPlace(meta, place string) string {
	meta = strings.ReplaceAll(meta, actionPlaceMarker, "\n")
	if place == "" {
		return meta
	}
	return meta + actionPlaceMarker + place
}

// splitActionPlace is the reverse of joinActionPlace.
func splitActionPlace(stored string) (meta, place string) {
	meta, place, _ = strings.Cut(stored, actionPlaceMarker)
	return meta, place
}

// actionExitCodeMarker carries the tool exit code in the existing free-text
// actions.meta column (the schema is frozen at migration 0016).
const actionExitCodeMarker = "\n__konsolai_exit_code="

// splitLegacyActionExitCode removes the marker and returns the recorded code;
// a row without the marker keeps nil (old rows may still parse "exit N").
func splitLegacyActionExitCode(meta string) (string, *int) {
	index := strings.LastIndex(meta, actionExitCodeMarker)
	if index < 0 {
		return meta, actionExitCodeFromText(meta)
	}
	start := index
	if start > 0 && meta[start-1] == '\n' {
		start--
	}
	valueStart := index + len(actionExitCodeMarker)
	valueEnd := len(meta)
	if newline := strings.IndexByte(meta[valueStart:], '\n'); newline >= 0 {
		valueEnd = valueStart + newline
	}
	code, err := strconv.Atoi(strings.TrimSpace(meta[valueStart:valueEnd]))
	cleaned := meta[:start] + meta[valueEnd:]
	if err != nil {
		return cleaned, actionExitCodeFromText(cleaned)
	}
	return cleaned, &code
}

// actionExitCodeFromText reads the historical "exit N" meta text; timeouts and
// other summaries carry no code.
func actionExitCodeFromText(meta string) *int {
	match := exitCodeMetaPattern.FindStringSubmatch(meta)
	if match == nil || len(match) < 2 {
		return nil
	}
	code, err := strconv.Atoi(match[1])
	if err != nil {
		return nil
	}
	return &code
}

var exitCodeMetaPattern = regexp.MustCompile(`(?i)\bexit\s+(-?\d+)`)

// actionStartedMarker is the legacy WEB-29 marker. It is READ-ONLY now: the
// column is authoritative, and this parser exists only for rows written during
// WEB-29 (dev/test data). It strips the marker before Meta is exposed.
const actionStartedMarker = "__konsolai_started_at="

// splitLegacyActionStarted removes the WEB-29 marker from meta and returns the
// time it carried. The marker was written as "\n__konsolai_started_at=<RFC3339Nano>".
func splitLegacyActionStarted(meta string) (string, *time.Time) {
	index := strings.LastIndex(meta, actionStartedMarker)
	if index < 0 {
		return meta, nil
	}
	start := index
	if start > 0 && meta[start-1] == '\n' {
		start--
	}
	valueStart := index + len(actionStartedMarker)
	valueEnd := len(meta)
	if newline := strings.IndexByte(meta[valueStart:], '\n'); newline >= 0 {
		valueEnd = valueStart + newline
	}
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(meta[valueStart:valueEnd]))
	cleaned := meta[:start] + meta[valueEnd:]
	if err != nil {
		return cleaned, nil
	}
	return cleaned, &parsed
}

func (s *Store) ListActions(ctx context.Context, sessionID string) ([]ActionRow, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT seq, tool, args, kind, COALESCE(decision, 'auto'), COALESCE(reject_reason, ''), is_error,
		       output, meta, duration_ms, started_at, COALESCE(tool_call_id, ''), exit_code FROM actions
		WHERE session_id = $1::uuid ORDER BY seq`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: list actions: %w", err)
	}
	defer rows.Close()
	var out []ActionRow
	for rows.Next() {
		var a ActionRow
		var meta string
		var started *time.Time
		var columnExit *int
		if err := rows.Scan(&a.Seq, &a.Tool, &a.Args, &a.Kind, &a.Decision, &a.RejectReason, &a.IsError,
			&a.Output, &meta, &a.DurationMS, &started, &a.ToolCallID, &columnExit); err != nil {
			return nil, fmt.Errorf("store: scan action: %w", err)
		}
		meta, a.Place = splitActionPlace(meta)
		a.Meta, a.StartedAt = splitLegacyActionStarted(meta)
		a.Meta, a.ExitCode = splitLegacyActionExitCode(a.Meta)
		if columnExit != nil {
			a.ExitCode = columnExit
		}
		if started != nil {
			a.StartedAt = started
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) ListFileChanges(ctx context.Context, sessionID string) ([]FileChangeRow, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT id, session_id::text, seq, path, existed_before, COALESCE(before_content, ''::bytea),
		       COALESCE(before_hash, ''), after_hash, diff, COALESCE(undo_blocked, '')
		FROM file_changes WHERE session_id = $1::uuid AND reverted_at IS NULL
		ORDER BY seq`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: list file changes: %w", err)
	}
	defer rows.Close()
	var out []FileChangeRow
	for rows.Next() {
		var c FileChangeRow
		if err := rows.Scan(&c.ID, &c.SessionID, &c.Seq, &c.Path, &c.ExistedBefore, &c.BeforeContent, &c.BeforeHash, &c.AfterHash, &c.Diff, &c.UndoBlocked); err != nil {
			return nil, fmt.Errorf("store: scan file change: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) RecentShellOutputs(ctx context.Context, profile string, limit int) ([]string, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	if limit < 1 {
		limit = 1
	}
	if limit > 5 {
		limit = 5
	}
	rows, err := s.pool.Query(ctx, `
		SELECT COALESCE(NULLIF(full_output, ''), output)
		FROM actions a
		JOIN sessions s ON s.id = a.session_id
		WHERE s.profile = $1 AND a.tool = 'run_shell'
		ORDER BY a.created_at DESC, a.seq DESC
		LIMIT $2`, profile, limit)
	if err != nil {
		return nil, fmt.Errorf("store: recent shell outputs: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, fmt.Errorf("store: scan shell output: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func clipString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

func (s *Store) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	d := time.Duration(0)
	if s != nil {
		d = s.queryTimeout
	}
	if d <= 0 {
		d = config.Builtin().StoreQueryTimeout()
	}
	return context.WithTimeout(ctx, d)
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func nullableJSON(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	return b
}
