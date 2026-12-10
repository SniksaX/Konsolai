package session

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/store"
)

// Default in-memory caps. The backend never grows past them: adding one more
// session/message/fact evicts the oldest item of that kind.
const (
	DefaultMaxSessions           = 64
	DefaultMaxMessagesPerSession = 256
	DefaultMaxFacts              = 512
	maxWebCacheEntries           = 256
	maxFileChangesPerSession     = 128
)

// MemoryOptions bounds the in-memory backend. Zero values use the defaults.
// The backend is explicit test/frontend infrastructure: no entry point passes it.
type MemoryOptions struct {
	MaxSessions           int
	MaxMessagesPerSession int
	MaxFacts              int
}

func (o MemoryOptions) withDefaults() MemoryOptions {
	if o.MaxSessions <= 0 {
		o.MaxSessions = DefaultMaxSessions
	}
	if o.MaxMessagesPerSession <= 0 {
		o.MaxMessagesPerSession = DefaultMaxMessagesPerSession
	}
	if o.MaxFacts <= 0 {
		o.MaxFacts = DefaultMaxFacts
	}
	return o
}

type memSession struct {
	store.Session
	messages []store.Message
	nextSeq  int
	closed   bool
}

type memProject struct {
	id       int64
	root     string
	kinds    []string
	commands []string
}

type memFact struct {
	store.Fact
	projectID *int64
}

type memWeb struct {
	title, text string
	expires     time.Time
}

type memFileChange struct {
	row store.FileChangeRow
}

// Memory is the bounded, concurrency-safe in-memory session service.
type Memory struct {
	mu             sync.Mutex
	opts           MemoryOptions
	closed         bool
	nextID         int64
	nextFact       int64
	sessions       map[string]*memSession
	order          []string // creation order for eviction
	projects       map[int64]*memProject
	projBy         map[string]int64
	userFacts      []memFact
	projFacts      map[int64][]memFact
	web            map[string]memWeb
	files          map[string][]store.FileChangeRow
	closedSessions map[string]bool
	llmCalls       map[string][]store.LLMCall
	agentRuns      map[string][]store.AgentRun
	agentTasks     map[string][]store.AgentTask
	actions        int
	// projectPrefs holds the F4 sidebar layout rows per profile, mirroring the
	// project_prefs migration: profile -> path -> row.
	projectPrefs map[string]map[string]store.ProjectPref
}

var _ Service = (*Memory)(nil)

// NewMemory returns an empty in-memory backend with the given caps.
func NewMemory(opts MemoryOptions) *Memory {
	return &Memory{
		opts:           opts.withDefaults(),
		sessions:       map[string]*memSession{},
		projects:       map[int64]*memProject{},
		projBy:         map[string]int64{},
		projFacts:      map[int64][]memFact{},
		web:            map[string]memWeb{},
		files:          map[string][]store.FileChangeRow{},
		closedSessions: map[string]bool{},
		llmCalls:       map[string][]store.LLMCall{},
		agentRuns:      map[string][]store.AgentRun{},
		agentTasks:     map[string][]store.AgentTask{},
		projectPrefs:   map[string]map[string]store.ProjectPref{},
	}
}

var (
	errMemoryClosed = errors.New("session: memory backend closed")
	errNoSession    = errors.New("session: no such session")
)

func (m *Memory) check() error {
	if m == nil || m.closed {
		return errMemoryClosed
	}
	return nil
}

func (m *Memory) NextSeq(_ context.Context, sessionID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return 0, err
	}
	s, ok := m.sessions[sessionID]
	if !ok {
		return 0, errNoSession
	}
	s.nextSeq++
	return s.nextSeq, nil
}

func (m *Memory) AppendMessage(_ context.Context, sessionID string, seq int, msg store.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	s, ok := m.sessions[sessionID]
	if !ok {
		return errNoSession
	}
	msg.Seq = seq
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = time.Now()
	}
	m.copyMessage(&msg)
	s.messages = append(s.messages, msg)
	if len(s.messages) > m.opts.MaxMessagesPerSession {
		s.messages = s.messages[len(s.messages)-m.opts.MaxMessagesPerSession:]
	}
	s.LastActivity = time.Now()
	return nil
}

func (m *Memory) copyMessage(msg *store.Message) {
	msg.Content = redact.String(msg.Content)
}

func (m *Memory) TouchSession(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	s, ok := m.sessions[id]
	if !ok {
		return errNoSession
	}
	s.LastActivity = time.Now()
	return nil
}

// SetSessionOwner records the owning process and refreshes the activity time.
func (m *Memory) SetSessionOwner(_ context.Context, id string, o store.Owner) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	s, ok := m.sessions[id]
	if !ok {
		return errNoSession
	}
	s.OwnerHost, s.OwnerPID, s.OwnerStart = o.Host, o.PID, o.Start
	s.LastActivity = time.Now()
	return nil
}

// CloseDeadOwnedSessions is the in-memory form of the store cleanup: the same
// abandonment rule, the same bounded scan (oldest activity first, at most
// store.DeadSessionScanLimit rows) and the same aborted end state.
func (m *Memory) CloseDeadOwnedSessions(_ context.Context, me store.Owner, unknownOlderThan time.Duration) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return 0, err
	}
	if unknownOlderThan <= 0 {
		return 0, errors.New("session: unknown-owner threshold must be positive")
	}
	now := time.Now()
	type candidate struct {
		id   string
		last time.Time
	}
	cands := make([]candidate, 0, len(m.sessions))
	for id, s := range m.sessions {
		if s.Status == "active" {
			cands = append(cands, candidate{id: id, last: s.LastActivity})
		}
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].last.Equal(cands[j].last) {
			return cands[i].id < cands[j].id
		}
		return cands[i].last.Before(cands[j].last)
	})
	if len(cands) > store.DeadSessionScanLimit {
		cands = cands[:store.DeadSessionScanLimit]
	}
	var closed int64
	for _, c := range cands {
		s := m.sessions[c.id]
		owner := store.Owner{Host: s.OwnerHost, PID: s.OwnerPID, Start: s.OwnerStart}
		if !store.IsAbandoned(me, owner, s.LastActivity, now, unknownOlderThan) {
			continue
		}
		s.Status = "aborted"
		ended := now
		s.EndedAt = &ended
		s.LastActivity = now
		closed++
	}
	return closed, nil
}

func (m *Memory) UnknownOwnerActiveSessions(_ context.Context, profile string, before time.Time) ([]store.UnknownOwnerSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, err
	}
	out := make([]store.UnknownOwnerSession, 0, 8)
	for id, s := range m.sessions {
		if s.Status != "active" || s.OwnerHost != "" || s.Profile != profile {
			continue
		}
		if !s.LastActivity.Before(before) {
			continue
		}
		out = append(out, store.UnknownOwnerSession{ID: id, CWD: s.CWD, LastActivity: s.LastActivity})
	}
	if len(out) > store.DeadSessionScanLimit {
		out = out[:store.DeadSessionScanLimit]
	}
	return out, nil
}

func (m *Memory) CloseSessionsAborted(_ context.Context, ids []string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return 0, err
	}
	now := time.Now()
	var closed int64
	for _, id := range ids {
		s, ok := m.sessions[id]
		if !ok || s.Status != "active" || s.OwnerHost != "" {
			continue
		}
		s.Status = "aborted"
		ended := now
		s.EndedAt = &ended
		s.LastActivity = now
		closed++
	}
	return closed, nil
}

func (m *Memory) RecordAction(context.Context, store.ActionIn) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	m.actions++
	return nil
}

func (m *Memory) RecordFileChange(_ context.Context, c store.FileChangeIn) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	if _, ok := m.sessions[c.SessionID]; !ok {
		return errNoSession
	}
	row := store.FileChangeRow{
		ID: int64(len(m.files[c.SessionID]) + 1), SessionID: c.SessionID, Seq: c.Seq,
		Path: c.Path, ExistedBefore: c.ExistedBefore, BeforeContent: c.Before, AfterHash: c.AfterHash, Diff: c.Diff,
	}
	m.files[c.SessionID] = append(m.files[c.SessionID], row)
	if len(m.files[c.SessionID]) > maxFileChangesPerSession {
		m.files[c.SessionID] = m.files[c.SessionID][len(m.files[c.SessionID])-maxFileChangesPerSession:]
	}
	return nil
}

func (m *Memory) GetWebCache(_ context.Context, url string) (title, text string, ok bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return "", "", false, err
	}
	w, ok := m.web[url]
	if !ok || time.Now().After(w.expires) {
		return "", "", false, nil
	}
	return w.title, w.text, true, nil
}

func (m *Memory) PutWebCache(_ context.Context, url, title, text string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	if ttl < time.Second {
		ttl = time.Second
	}
	title, text = redact.String(title), redact.String(text)
	if len(m.web) >= maxWebCacheEntries {
		oldest := ""
		var oldestAt time.Time
		for k, v := range m.web {
			if oldest == "" || v.expires.Before(oldestAt) {
				oldest, oldestAt = k, v.expires
			}
		}
		delete(m.web, oldest)
	}
	m.web[url] = memWeb{title: title, text: text, expires: time.Now().Add(ttl)}
	return nil
}

func (m *Memory) AddUserFact(_ context.Context, profile, fact, source string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return 0, err
	}
	m.nextFact++
	id := m.nextFact
	m.userFacts = append(m.userFacts, memFact{Fact: store.Fact{ID: id, Fact: redact.String(fact), Source: source, Scope: "user"}})
	if len(m.userFacts) > m.opts.MaxFacts {
		m.userFacts = m.userFacts[len(m.userFacts)-m.opts.MaxFacts:]
	}
	return id, nil
}

func (m *Memory) AddProjectFact(_ context.Context, projectID int64, fact string, sourceSession *string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return 0, err
	}
	m.nextFact++
	id := m.nextFact
	src := ""
	if sourceSession != nil {
		src = *sourceSession
	}
	pid := projectID
	m.projFacts[projectID] = append(m.projFacts[projectID], memFact{
		Fact: store.Fact{ID: id, Fact: redact.String(fact), Source: src, Scope: "project"}, projectID: &pid,
	})
	if len(m.projFacts[projectID]) > m.opts.MaxFacts {
		m.projFacts[projectID] = m.projFacts[projectID][len(m.projFacts[projectID])-m.opts.MaxFacts:]
	}
	return id, nil
}

func (m *Memory) UpsertProject(_ context.Context, root string, kinds, commands []string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return 0, err
	}
	if id, ok := m.projBy[root]; ok {
		p := m.projects[id]
		p.kinds, p.commands = append([]string(nil), kinds...), append([]string(nil), commands...)
		return id, nil
	}
	m.nextID++
	p := &memProject{id: m.nextID, root: root, kinds: append([]string(nil), kinds...), commands: append([]string(nil), commands...)}
	m.projects[p.id], m.projBy[root] = p, p.id
	return p.id, nil
}

// createdApprovalMode mirrors the stored column default: an empty mode means
// ask, and the in-memory backend never stores a mode the schema would refuse.
func createdApprovalMode(mode string) string {
	if !ValidApprovalMode(mode) {
		return ApprovalModeAsk
	}
	return mode
}

func (m *Memory) CreateSession(_ context.Context, ns store.NewSession) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return "", err
	}
	if len(m.order) >= m.opts.MaxSessions {
		oldest := m.order[0]
		m.order = m.order[1:]
		delete(m.sessions, oldest)
		delete(m.files, oldest)
	}
	m.nextID++
	id := fmt.Sprintf("mem-%d", m.nextID)
	now := time.Now()
	m.sessions[id] = &memSession{Session: store.Session{
		ID: id, Profile: ns.Profile, ProjectID: ns.ProjectID, CWD: ns.CWD, Mode: ns.Mode,
		Model: ns.Model, Title: redact.String(ns.Title), Status: "active", StartedAt: now, LastActivity: now,
		ApprovalMode: createdApprovalMode(ns.ApprovalMode),
	}}
	m.order = append(m.order, id)
	return id, nil
}

func (m *Memory) RecentSessions(_ context.Context, profile string, projectID *int64, cwd string, idle time.Duration, limit int) ([]store.RecentSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, err
	}
	if idle <= 0 {
		idle = time.Minute
	}
	if limit < 1 {
		limit = 3
	}
	cutoff := time.Now().Add(-idle)
	var out []store.RecentSession
	for _, id := range m.sortedIDs() {
		s := m.sessions[id]
		if s.Profile != profile || s.LastActivity.Before(cutoff) {
			continue
		}
		if s.Status != "active" && s.Status != "finished" && s.Status != "failed" {
			continue
		}
		if !here(projectID, cwd, s.Session) {
			continue
		}
		out = append(out, store.RecentSession{ID: s.ID, Title: s.Title, LastUserMessage: cutRunes(lastUser(s.messages), 120), Age: time.Since(s.LastActivity)})
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

func (m *Memory) UpdateSessionRoute(_ context.Context, id, mode, model string, projectID *int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	s, ok := m.sessions[id]
	if !ok {
		return errNoSession
	}
	s.Mode, s.Model = mode, model
	if projectID != nil {
		s.ProjectID = projectID
	}
	return nil
}

func (m *Memory) EndSession(_ context.Context, id, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	s, ok := m.sessions[id]
	if !ok {
		return errNoSession
	}
	now := time.Now()
	s.Status, s.EndedAt, s.LastActivity = status, &now, now
	return nil
}

// SetSessionLastReason stores the sanitized last failure reason in memory; an
// empty reason clears it, mirroring the Postgres backend.
func (m *Memory) SetSessionLastReason(_ context.Context, id, reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	s, ok := m.sessions[id]
	if !ok {
		return errNoSession
	}
	s.LastReason = reason
	return nil
}

func (m *Memory) SessionByID(_ context.Context, id string) (store.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return store.Session{}, err
	}
	s, ok := m.sessions[id]
	if !ok {
		return store.Session{}, errNoSession
	}
	return s.Session, nil
}

// SetSessionApprovalMode writes one in-memory session's page approval mode; an
// unknown mode is refused and a missing id returns ErrSessionNotFound, exactly
// like the Postgres backend.
func (m *Memory) SetSessionApprovalMode(_ context.Context, id, mode string) error {
	if !ValidApprovalMode(mode) {
		return ErrInvalidApprovalMode
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	s, ok := m.sessions[id]
	if !ok {
		return ErrSessionNotFound
	}
	s.ApprovalMode = mode
	return nil
}

func (m *Memory) LoadMessages(_ context.Context, sessionID string) ([]store.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, err
	}
	s, ok := m.sessions[sessionID]
	if !ok {
		return nil, errNoSession
	}
	return append([]store.Message(nil), s.messages...), nil
}

// LoadMessagesPage is the in-memory form of the stored message page: the same
// oldest→newest page, the same exclusive beforeSeq boundary and hasMore flag.
func (m *Memory) LoadMessagesPage(_ context.Context, sessionID string, limit, beforeSeq int) ([]store.Message, bool, error) {
	if limit < 1 {
		return nil, false, errors.New("session: load messages page: limit must be positive")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, false, err
	}
	s, ok := m.sessions[sessionID]
	if !ok {
		return nil, false, errNoSession
	}
	hi := len(s.messages)
	if beforeSeq > 0 {
		// Messages are stored in seq order; find the exclusive upper bound.
		hi = sort.Search(len(s.messages), func(i int) bool { return s.messages[i].Seq >= beforeSeq })
	}
	lo := hi - limit
	if lo < 0 {
		lo = 0
	}
	page := append([]store.Message(nil), s.messages[lo:hi]...)
	return page, lo > 0, nil
}

// ListActionsPage keeps the memory backend's actions empty, like ListActions.
func (m *Memory) ListActionsPage(context.Context, string, int) ([]store.ActionRow, bool, error) {
	return nil, false, nil
}

// ListFileChangesPage loads the newest bounded page of in-memory file changes.
func (m *Memory) ListFileChangesPage(_ context.Context, sessionID string, limit int) ([]store.FileChangeRow, bool, error) {
	if limit < 1 {
		return nil, false, errors.New("session: list file changes page: limit must be positive")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, false, err
	}
	rows := m.files[sessionID]
	lo := len(rows) - limit
	if lo < 0 {
		lo = 0
	}
	return append([]store.FileChangeRow(nil), rows[lo:]...), lo > 0, nil
}

func (m *Memory) SetCompact(_ context.Context, id string, upto int, summary string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	s, ok := m.sessions[id]
	if !ok {
		return errNoSession
	}
	u := upto
	s.CompactedUpto, s.CompactSummary, s.LastActivity = &u, summary, time.Now()
	return nil
}

func (m *Memory) ListFacts(_ context.Context, profile string, projectID *int64) (user, project []store.Fact, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, nil, err
	}
	for _, f := range m.userFacts {
		user = append(user, f.Fact)
	}
	if projectID != nil {
		for _, f := range m.projFacts[*projectID] {
			project = append(project, f.Fact)
		}
	}
	return user, project, nil
}

func (m *Memory) NumberedSessions(_ context.Context, profile string, projectID *int64, cwd string, limit int, hereOnly bool) ([]store.ListedSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, err
	}
	if limit < 1 {
		limit = 10
	}
	var out []store.ListedSession
	for _, id := range m.sortedIDs() {
		s := m.sessions[id]
		if s.Profile != profile || s.closed {
			continue
		}
		if hereOnly && !here(projectID, cwd, s.Session) {
			continue
		}
		out = append(out, store.ListedSession{Session: s.Session, FirstUser: cutRunes(firstUser(s.messages), 120), Intent: s.Mode})
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

func (m *Memory) ListFileChanges(_ context.Context, sessionID string) ([]store.FileChangeRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, err
	}
	return append([]store.FileChangeRow(nil), m.files[sessionID]...), nil
}

func (m *Memory) DeleteFact(_ context.Context, scope string, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	switch scope {
	case "user":
		for i, f := range m.userFacts {
			if f.ID == id {
				m.userFacts = append(m.userFacts[:i], m.userFacts[i+1:]...)
				return nil
			}
		}
	case "project":
		for pid, list := range m.projFacts {
			for i, f := range list {
				if f.ID == id {
					m.projFacts[pid] = append(list[:i], list[i+1:]...)
					return nil
				}
			}
		}
	default:
		return fmt.Errorf("session: delete fact: unknown scope %q", scope)
	}
	return fmt.Errorf("session: delete fact: id %d not found", id)
}

func (m *Memory) Close() {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
}

func (m *Memory) sortedIDs() []string {
	ids := make([]string, 0, len(m.sessions))
	for id := range m.sessions {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		return m.sessions[ids[i]].LastActivity.After(m.sessions[ids[j]].LastActivity)
	})
	return ids
}

func here(projectID *int64, cwd string, s store.Session) bool {
	if projectID != nil {
		return s.ProjectID != nil && *s.ProjectID == *projectID
	}
	return s.CWD == cwd
}

func lastUser(msgs []store.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			return msgs[i].Content
		}
	}
	return ""
}

func firstUser(msgs []store.Message) string {
	for _, m := range msgs {
		if m.Role == "user" {
			return m.Content
		}
	}
	return ""
}

func cutRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func (m *Memory) ListActions(context.Context, string) ([]store.ActionRow, error) {
	return nil, nil
}

func (m *Memory) RecentShellOutputs(context.Context, string, int) ([]string, error) {
	return nil, nil
}

func (m *Memory) CloseSessions(_ context.Context, profile string, projectID *int64, cwd string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return 0, err
	}
	var n int64
	for _, s := range m.sessions {
		if s.Profile != profile || m.closedSessions[s.ID] || !here(projectID, cwd, s.Session) {
			continue
		}
		m.closedSessions[s.ID] = true
		n++
	}
	return n, nil
}

func (m *Memory) UsageReport(context.Context, *time.Time) (store.UsageReport, error) {
	return store.UsageReport{}, nil
}

func (m *Memory) SchemaVersion(context.Context) (int, error) { return store.LatestVersion() }

func (m *Memory) WelcomeMemory(_ context.Context, _ string, projectID *int64) (int, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return 0, 0, err
	}
	facts := len(m.userFacts)
	if projectID != nil {
		facts += len(m.projFacts[*projectID])
	}
	return facts, len(m.sessions), nil
}

func (m *Memory) WelcomeRecent(_ context.Context, profile string, projectID *int64, cwd string, limit int) ([]store.WelcomeRow, store.WelcomeRow, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, store.WelcomeRow{}, false, err
	}
	if limit < 1 {
		limit = 4
	}
	var rows []store.WelcomeRow
	for _, id := range m.sortedIDs() {
		s := m.sessions[id]
		if s.Profile != profile || m.closedSessions[id] {
			continue
		}
		if len(rows) == limit {
			break
		}
		rows = append(rows, store.WelcomeRow{Title: s.Title, FirstUser: cutRunes(firstUser(s.messages), 120), Intent: s.Mode, CWD: s.CWD, LastAt: s.LastActivity, Here: here(projectID, cwd, s.Session)})
	}
	if len(rows) == 0 {
		return nil, store.WelcomeRow{}, false, nil
	}
	return rows, rows[0], true, nil
}

func (m *Memory) ModelRate(context.Context, string, int) (*float64, error) { return nil, nil }

func (m *Memory) PruneIfDue(context.Context, int) error { return nil }
