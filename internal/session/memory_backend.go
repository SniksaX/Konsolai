package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/store"
)

// Default in-memory caps. The backend never grows past them; memory_limits.go
// says what is dropped.
const (
	DefaultMaxSessions           = 64
	DefaultMaxMessagesPerSession = 2000
	DefaultMaxFacts              = 512
)

// MemoryOptions bounds the in-memory backend. Zero values use the defaults.
// `konsolai web` uses this backend when no database is available.
type MemoryOptions struct {
	MaxSessions           int
	MaxMessagesPerSession int
	MaxFacts              int
	MaxSessionBytes       int
	MaxTotalBytes         int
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
	if o.MaxSessionBytes <= 0 {
		o.MaxSessionBytes = DefaultMaxSessionBytes
	}
	if o.MaxTotalBytes <= 0 {
		o.MaxTotalBytes = DefaultMaxTotalBytes
	}
	return o
}

type memSession struct {
	store.Session
	messages []store.Message
	nextSeq  int
	bytes    int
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

// Memory is the bounded, concurrency-safe in-memory session service.
type Memory struct {
	mu             sync.Mutex
	opts           MemoryOptions
	closed         bool
	nextID         int64
	nextFact       int64
	sessions       map[string]*memSession
	order          []string // creation order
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
	actions        map[string][]memAction
	nextRow        int64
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
		actions:        map[string][]memAction{},
		projectPrefs:   map[string]map[string]store.ProjectPref{},
	}
}

var (
	errMemoryClosed = errors.New("session: memory backend closed")
	errNoSession    = fmt.Errorf("session: no such session: %w", ErrSessionNotFound)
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
	msg = store.MaskMessage(msg)
	msg.Content, msg.ToolCalls = clipText(msg.Content, maxTextBytes), ownJSON(msg.ToolCalls)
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
	s.messages = append(s.messages, msg)
	s.LastActivity = time.Now()
	m.settle(sessionID, msg.Role == "user")
	return nil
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

func (m *Memory) RecordAction(_ context.Context, a store.ActionIn) error {
	row, full, err := store.MaskAction(a)
	if err != nil {
		return err
	}
	if row.Args = ownJSON(row.Args); row.Args == nil {
		row.Args = []byte("{}")
	}
	row.Meta, row.RejectReason = clipText(row.Meta, maxTextBytes), clipText(row.RejectReason, maxTextBytes)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	if _, ok := m.sessions[a.SessionID]; !ok {
		return errNoSession
	}
	m.nextRow++
	m.actions[a.SessionID] = newest(append(m.actions[a.SessionID], memAction{row: row, full: full, at: m.nextRow}), maxActionsPerSession)
	m.settle(a.SessionID, false)
	return nil
}

func (m *Memory) RecordFileChange(_ context.Context, c store.FileChangeIn) error {
	row := store.MaskFileChange(c)
	row.Diff, row.BeforeContent = clipText(row.Diff, maxTextBytes), append([]byte(nil), row.BeforeContent...)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	if _, ok := m.sessions[c.SessionID]; !ok {
		return errNoSession
	}
	m.nextRow++
	row.ID = m.nextRow
	m.files[c.SessionID] = newest(append(m.files[c.SessionID], row), maxFileChangesPerSession)
	m.settle(c.SessionID, false)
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
	title, text = clipText(redact.String(title), maxTextBytes), clipText(redact.String(text), maxTextBytes)
	delete(m.web, url)
	used := len(title) + len(text)
	for _, w := range m.web {
		used += len(w.title) + len(w.text)
	}
	for len(m.web) > 0 && (len(m.web) >= maxWebCacheEntries || used > maxWebCacheBytes) {
		oldest := ""
		var oldestAt time.Time
		for k, v := range m.web {
			if oldest == "" || v.expires.Before(oldestAt) {
				oldest, oldestAt = k, v.expires
			}
		}
		used -= len(m.web[oldest].title) + len(m.web[oldest].text)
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
	m.userFacts = append(m.userFacts, memFact{Fact: store.Fact{ID: id, Fact: clipText(redact.String(fact), maxFactBytes), Source: source, Scope: "user"}})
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
		Fact: store.Fact{ID: id, Fact: clipText(redact.String(fact), maxFactBytes), Source: src, Scope: "project"}, projectID: &pid,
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
	for len(m.order) >= m.opts.MaxSessions {
		m.forget(m.idlest(""))
	}
	m.nextID++
	id := fmt.Sprintf("mem-%d", m.nextID)
	now := time.Now()
	m.sessions[id] = &memSession{Session: store.Session{
		ID: id, Kind: cmp.Or(ns.Kind, store.KindCode), Profile: ns.Profile, ProjectID: ns.ProjectID, CWD: ns.CWD, Mode: ns.Mode,
		Model: ns.Model, Title: clipText(redact.String(ns.Title), maxTextBytes), Status: "active", StartedAt: now, LastActivity: now,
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
	s.LastReason = redact.String(reason)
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

// ListActionsPage loads the newest bounded page of in-memory actions.
func (m *Memory) ListActionsPage(ctx context.Context, sessionID string, limit int) ([]store.ActionRow, bool, error) {
	if limit < 1 {
		return nil, false, errors.New("session: list actions page: limit must be positive")
	}
	rows, err := m.ListActions(ctx, sessionID)
	if err != nil {
		return nil, false, err
	}
	rows = slices.DeleteFunc(rows, func(a store.ActionRow) bool {
		return a.Tool == store.QuestionTool || a.Tool == store.ChoiceTool || a.Tool == store.KnownTool
	})
	return newest(rows, limit), len(rows) > limit, nil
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
	s.CompactedUpto, s.CompactSummary, s.LastActivity = &u, clipText(summary, maxTextBytes), time.Now()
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
	return m.listSessions(profile, limit, func(s store.Session) bool { return !hereOnly || here(projectID, cwd, s) })
}

func (m *Memory) SessionsOfKind(_ context.Context, profile, kind, _ string, limit int) ([]store.ListedSession, error) {
	return m.listSessions(profile, limit, func(s store.Session) bool { return s.Kind == kind })
}

func (m *Memory) listSessions(profile string, limit int, wanted func(store.Session) bool) ([]store.ListedSession, error) {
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
		if s.Profile != profile || m.closedSessions[id] || !wanted(s.Session) {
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
	return store.Here(projectID, cwd, s)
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

func (m *Memory) ListActions(_ context.Context, sessionID string) ([]store.ActionRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, err
	}
	out := make([]store.ActionRow, len(m.actions[sessionID]))
	for i, a := range m.actions[sessionID] {
		out[i] = a.row
	}
	return out, nil
}

// RecentShellOutputs returns the newest run_shell outputs of the profile, at
// most five like the Postgres backend.
func (m *Memory) RecentShellOutputs(_ context.Context, profile string, limit int) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, err
	}
	var shells []memAction
	for id, rows := range m.actions {
		if m.sessions[id].Profile == profile {
			shells = append(shells, keep(rows, func(a memAction) bool { return a.row.Tool == "run_shell" })...)
		}
	}
	sort.Slice(shells, func(i, j int) bool { return shells[i].at > shells[j].at })
	var out []string
	for _, a := range shells[:min(len(shells), max(1, min(limit, 5)))] {
		out = append(out, a.full)
	}
	return out, nil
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
		rows = append(rows, store.WelcomeRow{Title: s.Title, FirstUser: cutRunes(firstUser(s.messages), 120), Intent: s.Mode, Kind: s.Kind, CWD: s.CWD, LastAt: s.LastActivity, Here: here(projectID, cwd, s.Session)})
	}
	if len(rows) == 0 {
		return nil, store.WelcomeRow{}, false, nil
	}
	return rows, rows[0], true, nil
}

func (m *Memory) ModelRate(context.Context, string, int) (*float64, error) { return nil, nil }

func (m *Memory) PruneIfDue(context.Context, int) error { return nil }
