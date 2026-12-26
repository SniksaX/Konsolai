package session

import (
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// Limits of the in-memory backend. Row counts alone do not bound memory: one
// row can hold a whole file. So each session, all sessions together and the web
// cache also have a byte limit. At a limit:
//   - a new user message drops the oldest whole turns of its session until a
//     quarter of the limit is free for the new turn;
//   - inside a running turn, the oldest rows of the largest kind go (messages
//     that are not from the user, actions, file changes, model calls, agent
//     runs), never the newest one;
//   - over the session count or the total, the session idle the longest goes.
const (
	DefaultMaxSessionBytes = 16 << 20
	DefaultMaxTotalBytes   = 64 << 20

	maxActionsPerSession     = 2000
	maxFileChangesPerSession = 1000
	maxAgentTasksPerSession  = 256
	maxWebCacheEntries       = 256
	maxWebCacheBytes         = 8 << 20
	maxFactBytes             = 8 << 10

	// maxTextBytes cuts one text. A JSON value over maxJSONBytes is dropped,
	// because half of it would not parse.
	maxTextBytes = 1 << 20
	maxJSONBytes = 8 << 20
	// rowOverhead is the assumed cost of a row besides its texts.
	rowOverhead = 256
)

func clipText(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}

// ownJSON detaches a JSON value from its caller; an oversized one is dropped.
func ownJSON(raw []byte) []byte {
	if len(raw) > maxJSONBytes {
		return nil
	}
	return append([]byte(nil), raw...)
}

// memAction is one kept action plus its longer output for /output.
type memAction struct {
	row  store.ActionRow
	full string
	at   int64 // order across sessions, newest highest
}

func messageBytes(m store.Message) int {
	return rowOverhead + len(m.Content) + len(m.ToolCalls) + len(m.CWD)
}

func actionBytes(a memAction) int {
	return rowOverhead + len(a.row.Args) + len(a.row.Output) + len(a.row.Meta) + len(a.row.RejectReason) + len(a.full)
}

func fileBytes(c store.FileChangeRow) int {
	return rowOverhead + len(c.Path) + len(c.BeforeContent) + len(c.Diff)
}

func callBytes(c store.LLMCall) int {
	return rowOverhead + len(c.ReasoningText) + len(c.ToolCalls) + len(c.RateLimits)
}

func runBytes(r store.AgentRun) int {
	return rowOverhead + len(r.Task) + len(r.Summary) + len(r.Error) + len(r.Transcript)
}

func taskBytes(t store.AgentTask) int {
	return rowOverhead + len(t.Title) + len(t.Brief) + len(t.Acceptance) + len(t.Targets) + len(t.DependsOn)
}

func sumBytes[T any](rows []T, size func(T) int) int {
	n := 0
	for _, r := range rows {
		n += size(r)
	}
	return n
}

// newest keeps the last n rows in a fresh array, so the dropped ones are freed.
func newest[T any](rows []T, n int) []T {
	if len(rows) <= n {
		return rows
	}
	return append([]T(nil), rows[len(rows)-n:]...)
}

func keep[T any](rows []T, ok func(T) bool) []T {
	out := make([]T, 0, len(rows))
	for _, r := range rows {
		if ok(r) {
			out = append(out, r)
		}
	}
	return out
}

func (m *Memory) sessionBytes(id string) int {
	return sumBytes(m.sessions[id].messages, messageBytes) + sumBytes(m.actions[id], actionBytes) +
		sumBytes(m.files[id], fileBytes) + sumBytes(m.llmCalls[id], callBytes) +
		sumBytes(m.agentRuns[id], runBytes) + sumBytes(m.agentTasks[id], taskBytes)
}

// settle applies the limits after a write to id. newTurn marks a new user
// message: only then may whole turns go, because the rows of a running turn
// carry its number, which counts the stored user messages.
func (m *Memory) settle(id string, newTurn bool) {
	s := m.sessions[id]
	over := func(messages, bytes int) bool {
		s.bytes = m.sessionBytes(id)
		return len(s.messages) > messages || s.bytes > bytes
	}
	rows, size := m.opts.MaxMessagesPerSession, m.opts.MaxSessionBytes
	for newTurn && over(rows-rows/4, size-size/4) && m.dropOldestTurn(id) {
	}
	for over(rows, size) && m.dropOldestRow(id) {
	}
	total := 0
	for _, other := range m.sessions {
		total += other.bytes
	}
	for total > m.opts.MaxTotalBytes {
		victim := m.idlest(id)
		if victim == "" {
			return
		}
		total -= m.sessions[victim].bytes
		m.forget(victim)
	}
}

// dropOldestTurn removes everything before the second user message and
// renumbers the turns that stay.
func (m *Memory) dropOldestTurn(id string) bool {
	s := m.sessions[id]
	cut, users := 0, 0
	for i, msg := range s.messages {
		if msg.Role == "user" {
			if users++; users == 2 {
				cut = i
				break
			}
		}
	}
	if users < 2 {
		return false
	}
	first := s.messages[cut].Seq
	s.messages = append([]store.Message(nil), s.messages[cut:]...)
	m.actions[id] = keep(m.actions[id], func(a memAction) bool { return a.row.Seq >= first })
	m.files[id] = keep(m.files[id], func(c store.FileChangeRow) bool { return c.Seq >= first })
	m.llmCalls[id] = keep(m.llmCalls[id], func(c store.LLMCall) bool { return c.Turn > 1 })
	m.agentRuns[id] = keep(m.agentRuns[id], func(r store.AgentRun) bool { return r.Turn > 1 })
	m.agentTasks[id] = keep(m.agentTasks[id], func(t store.AgentTask) bool { return t.Turn > 1 })
	for i := range m.llmCalls[id] {
		m.llmCalls[id][i].Turn--
	}
	for i := range m.agentRuns[id] {
		m.agentRuns[id][i].Turn--
	}
	for i := range m.agentTasks[id] {
		m.agentTasks[id][i].Turn--
	}
	return true
}

// dropOldestRow removes the oldest row of the kind that uses the most memory.
func (m *Memory) dropOldestRow(id string) bool {
	s := m.sessions[id]
	oldestReply := -1
	for i, msg := range s.messages[:max(len(s.messages)-1, 0)] {
		if msg.Role != "user" {
			oldestReply = i
			break
		}
	}
	if len(s.messages) > m.opts.MaxMessagesPerSession && oldestReply >= 0 {
		s.messages = append(s.messages[:oldestReply:oldestReply], s.messages[oldestReply+1:]...)
		return true
	}
	kinds := []struct {
		ok    bool
		bytes int
		drop  func()
	}{
		{oldestReply >= 0, sumBytes(s.messages, messageBytes), func() {
			s.messages = append(s.messages[:oldestReply:oldestReply], s.messages[oldestReply+1:]...)
		}},
		{len(m.actions[id]) > 1, sumBytes(m.actions[id], actionBytes), func() { m.actions[id] = newest(m.actions[id], len(m.actions[id])-1) }},
		{len(m.files[id]) > 1, sumBytes(m.files[id], fileBytes), func() { m.files[id] = newest(m.files[id], len(m.files[id])-1) }},
		{len(m.llmCalls[id]) > 1, sumBytes(m.llmCalls[id], callBytes), func() { m.llmCalls[id] = newest(m.llmCalls[id], len(m.llmCalls[id])-1) }},
		{len(m.agentRuns[id]) > 1, sumBytes(m.agentRuns[id], runBytes), func() { m.agentRuns[id] = newest(m.agentRuns[id], len(m.agentRuns[id])-1) }},
	}
	best := -1
	for i, k := range kinds {
		if k.ok && (best < 0 || k.bytes > kinds[best].bytes) {
			best = i
		}
	}
	if best < 0 {
		return false
	}
	kinds[best].drop()
	return true
}

// idlest returns the session with the oldest activity, except the given one. A
// session with a running turn is refreshed at least every 30 s, and one still
// marked active is chosen only when nothing else is left.
func (m *Memory) idlest(except string) string {
	best := ""
	for _, id := range m.order {
		if id == except {
			continue
		}
		s, b := m.sessions[id], m.sessions[best]
		if b == nil || (s.Status != "active" && b.Status == "active") ||
			((s.Status == "active") == (b.Status == "active") && s.LastActivity.Before(b.LastActivity)) {
			best = id
		}
	}
	return best
}

// forget removes one session and every row of it.
func (m *Memory) forget(id string) {
	delete(m.sessions, id)
	delete(m.actions, id)
	delete(m.files, id)
	delete(m.closedSessions, id)
	delete(m.llmCalls, id)
	delete(m.agentRuns, id)
	delete(m.agentTasks, id)
	m.order = keep(m.order, func(other string) bool { return other != id })
	if err := pictures.Delete(id); err != nil {
		trace.Error("store", "delete pictures", "session", id, "error", err)
	}
}
