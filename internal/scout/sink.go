package scout

import (
	"strings"
	"sync"

	"github.com/SniksaX/Konsolai/internal/event"
)

// sink is the event stream of one scout. It keeps the scout's final answer
// (its summary) for the runner and forwards only the scout's tool, model and
// reasoning frames, tagged with the scout id, to a parent frontend that renders the live
// stream. Everything else (answer text, busy and status frames, stats, plan
// and question frames) stays inside the scout: a child never shows an answer
// or a question as the parent's, and the terminal never sees scout frames.
type sink struct {
	parent  event.Sink
	id      string
	forward bool

	mu     sync.Mutex
	answer string
}

// Sink is the stream of a child agent with its own loop, such as a worker of a team:
// parent gets its tool, model and reasoning frames, with the id of the agent.
func Sink(parent event.Sink, id string) event.Sink { return newSink(parent, id) }

func newSink(parent event.Sink, id string) *sink {
	return &sink{parent: parent, id: id, forward: event.WantsLiveEvents(parent)}
}

// WantsLiveEvents opts the scout's loop into live tool output, so the page can
// show it; the frames only leave through Emit's filter.
func (s *sink) WantsLiveEvents() bool { return s.forward }

// Emit keeps the answer and forwards the tagged tool and model frames.
func (s *sink) Emit(e event.Event) {
	switch typed := e.(type) {
	case event.AnswerEnded:
		if text := strings.TrimSpace(typed.Text); text != "" {
			s.mu.Lock()
			s.answer = text
			s.mu.Unlock()
		}
		return
	case event.ToolStarted:
		typed.Agent = s.id
		s.emit(typed)
	case event.ToolFinished:
		typed.Agent = s.id
		s.emit(typed)
	case event.ToolRejected:
		typed.Agent = s.id
		s.emit(typed)
	case event.ToolOutput:
		typed.Agent = s.id
		s.emit(typed)
	case event.ModelCall:
		typed.Agent = s.id
		s.emit(typed)
	case event.ModelRetry:
		typed.Agent = s.id
		s.emit(typed)
	case event.ReasoningDelta:
		// Already masked as a stream where the scout's loop built it.
		typed.Agent = s.id
		s.emit(typed)
	}
}

// emit sends one frame to a live parent only. Every scout runs in its own
// goroutine and forwards here at the same time; forward and parent never
// change after newSink and the parent sink is safe for many emitters (the
// event.Sink contract), so no lock is taken here.
func (s *sink) emit(e event.Event) {
	if s.forward && s.parent != nil {
		s.parent.Emit(e)
	}
}

// Answer is the scout's final answer text, or "" when it gave none.
func (s *sink) Answer() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.answer
}
