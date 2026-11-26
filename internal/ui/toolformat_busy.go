package ui

import (
	"io"
	"time"
)

// ToolBusy is the terminal busy indicator for one tool operation. It is the
// historical spinner, so its bytes do not change.
func ToolBusy(label string) func() { return Start(label) }

// ToolQuietSink is the terminal QuietSink for a shell call: the spinner only
// appears after the child output stays silent for the given time.
type ToolQuietSink struct {
	q *Quiet
}

// ToolQuiet starts a deferred busy indicator. The caller owns Stop.
func ToolQuiet(label string, silence time.Duration) *ToolQuietSink {
	return &ToolQuietSink{q: NewQuiet(label, silence)}
}

// Tee wraps out so every write also feeds the silence watch.
func (s *ToolQuietSink) Tee(out io.Writer) io.Writer {
	if s == nil || s.q == nil {
		return out
	}
	return s.q.Tee(out)
}

// Stop ends the watch and clears any painted spinner line.
func (s *ToolQuietSink) Stop() {
	if s == nil || s.q == nil {
		return
	}
	s.q.Stop()
}
