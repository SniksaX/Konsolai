package session

import (
	"context"

	"github.com/SniksaX/Konsolai/internal/store"
)

// ErrNoLastUserMessage is the regenerate not-found sentinel: the session exists
// but has no user message to replay. The page answers 404.
var ErrNoLastUserMessage = store.ErrNoLastUserMessage

// RegeneratePoint and RegenerateCounts re-export the store shapes so the web
// adapter shares them without reaching into the store.
type (
	RegeneratePoint  = store.RegeneratePoint
	RegenerateCounts = store.RegenerateCounts
)

// RegeneratePoint reads the last user message of one session of profile and the
// still-applied file changes recorded after it. Both backends return
// ErrSessionNotFound for an unknown or another profile's id and
// ErrNoLastUserMessage for a session with no user message.
func (p *Postgres) RegeneratePoint(ctx context.Context, profile, id string) (RegeneratePoint, error) {
	st, err := p.store()
	if err != nil {
		return RegeneratePoint{}, err
	}
	return st.RegeneratePoint(ctx, profile, id)
}

// RegenerateFileChanges lists the still-applied file changes after the last
// user message, newest first, in the order the undo machinery applies them.
func (p *Postgres) RegenerateFileChanges(ctx context.Context, profile, id string) ([]store.FileChangeRow, error) {
	st, err := p.store()
	if err != nil {
		return nil, err
	}
	return st.RegenerateFileChanges(ctx, profile, id)
}

// MarkReverted records that one file change was undone.
func (p *Postgres) MarkReverted(ctx context.Context, id int64) error {
	st, err := p.store()
	if err != nil {
		return err
	}
	return st.MarkReverted(ctx, id)
}

// DeleteRegenerateTail removes every stored message, action, file change and
// turn_stats row after the session's last user message, keeping that user row
// and everything before it. See store.DeleteRegenerateTail for the transaction
// and compact-state rules.
func (p *Postgres) DeleteRegenerateTail(ctx context.Context, profile, id string) (RegenerateCounts, error) {
	st, err := p.store()
	if err != nil {
		return RegenerateCounts{}, err
	}
	return st.DeleteRegenerateTail(ctx, profile, id)
}

// RegeneratePoint is the in-memory counterpart.
func (m *Memory) RegeneratePoint(_ context.Context, profile, id string) (RegeneratePoint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return RegeneratePoint{}, err
	}
	s, ok := m.sessions[id]
	if !ok || s.Profile != profile {
		return RegeneratePoint{}, ErrSessionNotFound
	}
	var point RegeneratePoint
	for _, msg := range s.messages {
		if msg.Role == "user" && msg.Seq > point.LastUserSeq {
			point.LastUserSeq = msg.Seq
			point.LastUserText = msg.Content
			point.LastUserAttachments = msg.Attachments
		}
	}
	if point.LastUserSeq == 0 {
		return RegeneratePoint{}, ErrNoLastUserMessage
	}
	for _, row := range m.files[id] {
		if row.Seq > point.LastUserSeq {
			point.FilesChanged++
		}
	}
	return point, nil
}

// RegenerateFileChanges is the in-memory counterpart.
func (m *Memory) RegenerateFileChanges(_ context.Context, profile, id string) ([]store.FileChangeRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return nil, err
	}
	if s, ok := m.sessions[id]; !ok || s.Profile != profile {
		return nil, ErrSessionNotFound
	}
	lastSeq := m.lastUserSeqLocked(id)
	if lastSeq == 0 {
		return nil, ErrNoLastUserMessage
	}
	rows := m.files[id]
	out := make([]store.FileChangeRow, 0, len(rows))
	for _, row := range rows {
		if row.Seq > lastSeq {
			out = append(out, row)
		}
	}
	// Newest first, matching the Postgres order.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// MarkReverted is the in-memory counterpart. It drops the row: nothing reads a
// change that was undone.
func (m *Memory) MarkReverted(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return err
	}
	for sessionID, rows := range m.files {
		if left := keep(rows, func(r store.FileChangeRow) bool { return r.ID != id }); len(left) < len(rows) {
			m.files[sessionID] = left
			m.sessions[sessionID].bytes = m.sessionBytes(sessionID)
			break
		}
	}
	return nil
}

// DeleteRegenerateTail is the in-memory counterpart: it drops the messages,
// actions and file changes after the last user message. The in-memory backend
// stores no turn stats, so that counter is always 0. A compact summary that
// covered the deleted tail is cleared with its bound; a summary over kept
// messages is left alone, exactly like the Postgres backend.
func (m *Memory) DeleteRegenerateTail(_ context.Context, profile, id string) (RegenerateCounts, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.check(); err != nil {
		return RegenerateCounts{}, err
	}
	s, ok := m.sessions[id]
	if !ok || s.Profile != profile {
		return RegenerateCounts{}, ErrSessionNotFound
	}
	lastSeq := m.lastUserSeqLocked(id)
	if lastSeq == 0 {
		return RegenerateCounts{}, ErrNoLastUserMessage
	}
	var counts RegenerateCounts
	kept := s.messages[:0]
	for _, msg := range s.messages {
		if msg.Seq > lastSeq {
			counts.Messages++
			continue
		}
		kept = append(kept, msg)
	}
	s.messages = kept
	keptActions := keep(m.actions[id], func(a memAction) bool { return a.row.Seq <= lastSeq })
	counts.Actions = int64(len(m.actions[id]) - len(keptActions))
	m.actions[id] = keptActions
	files := m.files[id]
	keptFiles := files[:0]
	for _, row := range files {
		if row.Seq > lastSeq {
			counts.FileChanges++
			continue
		}
		keptFiles = append(keptFiles, row)
	}
	m.files[id] = keptFiles
	if s.CompactedUpto != nil && *s.CompactedUpto > lastSeq {
		s.CompactedUpto, s.CompactSummary = nil, ""
	}
	// The deeper-trajectory rows of the re-run turn go too; the turn number is
	// the count of stored user messages, the rule the recorder uses.
	lastTurn := 0
	for _, msg := range s.messages {
		if msg.Role == "user" {
			lastTurn++
		}
	}
	if calls := m.llmCalls[id]; len(calls) > 0 {
		keptCalls := calls[:0]
		for _, call := range calls {
			if call.Turn >= lastTurn {
				continue
			}
			keptCalls = append(keptCalls, call)
		}
		m.llmCalls[id] = keptCalls
	}
	if runs := m.agentRuns[id]; len(runs) > 0 {
		keptRuns := runs[:0]
		for _, run := range runs {
			if run.Turn >= lastTurn {
				continue
			}
			keptRuns = append(keptRuns, run)
		}
		m.agentRuns[id] = keptRuns
	}
	m.agentTasks[id] = keep(m.agentTasks[id], func(t store.AgentTask) bool { return t.Turn < lastTurn })
	s.bytes = m.sessionBytes(id)
	return counts, nil
}

// lastUserSeqLocked returns the seq of the session's last user message, or 0.
func (m *Memory) lastUserSeqLocked(id string) int {
	s, ok := m.sessions[id]
	if !ok {
		return 0
	}
	last := 0
	for _, msg := range s.messages {
		if msg.Role == "user" && msg.Seq > last {
			last = msg.Seq
		}
	}
	return last
}
