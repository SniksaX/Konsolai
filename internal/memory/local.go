package memory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/statedir"
)

const (
	lastSessionFile = "last_session.json"
	lastSessionKeep = 20
)

type LastSession struct {
	Profile        string        `json:"profile"`
	CWD            string        `json:"cwd"`
	Title          string        `json:"title"`
	UpdatedAt      time.Time     `json:"updated_at"`
	Messages       []llm.Message `json:"messages"`
	CompactSummary string        `json:"compact_summary,omitempty"`
	CompactedUpto  int           `json:"compacted_upto,omitempty"`
}

func StateDir() string { return statedir.Dir() }

func LastPath() string {
	return filepath.Join(StateDir(), lastSessionFile)
}

func redactMessage(m llm.Message) llm.Message {
	// Thinking text is replayed inside one tool turn only; it is never part of
	// the saved session.
	m.ReasoningContent = ""
	m.Content = redact.String(m.Content)
	if len(m.ToolCalls) == 0 {
		return m
	}
	calls := make([]llm.ToolCall, len(m.ToolCalls))
	copy(calls, m.ToolCalls)
	for i := range calls {
		calls[i].Function.Arguments = redact.Arguments(calls[i].Function.Arguments)
	}
	m.ToolCalls = calls
	return m
}

func keepNonSystem(msgs []llm.Message) []llm.Message {
	out := make([]llm.Message, 0, len(msgs))
	for _, m := range msgs {
		if m.Role == llm.RoleSystem && !llm.IsOutcome(m) {
			continue
		}
		out = append(out, redactMessage(m))
	}
	if len(out) > lastSessionKeep {
		out = out[len(out)-lastSessionKeep:]
	}
	return out
}

func LoadLast(profile, cwd string, idle time.Duration) (LastSession, bool) {
	b, err := os.ReadFile(LastPath())
	if err != nil {
		return LastSession{}, false
	}
	var s LastSession
	if err := json.Unmarshal(b, &s); err != nil {
		return LastSession{}, false
	}
	if s.Profile != profile || s.CWD != cwd {
		return LastSession{}, false
	}
	if idle > 0 && !s.UpdatedAt.IsZero() && time.Since(s.UpdatedAt) > idle {
		return LastSession{}, false
	}
	return s, true
}

// ClearLast forgets the local copy of the last session, with the pictures of a
// terminal without a database.
func ClearLast() error {
	_ = pictures.Delete("")
	err := os.Remove(LastPath())
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func SaveLast(s LastSession) error {
	dir := StateDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	s.UpdatedAt = time.Now()
	s.Messages = keepNonSystem(s.Messages)
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, lastSessionFile+".tmp")
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, LastPath()); err != nil {
		return err
	}
	return os.Chmod(LastPath(), 0600)
}
