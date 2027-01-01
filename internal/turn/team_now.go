package turn

import (
	"sync"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/scout"
)

const (
	// nowEvery is the shortest time between two states of one worker in the same phase.
	nowEvery = 500 * time.Millisecond
	// nowText is how many bytes of the newest thoughts a state has.
	nowText = 6000
)

// workerSink is the stream of one worker. Its steps go out as they are. What it thinks
// and writes goes out as event.AgentNow, one small state again and again, because many
// workers with every piece of text would push the steps out of the stream.
type workerSink struct {
	event.Sink // the steps
	page       event.Sink
	clock      func() time.Time

	mu   sync.Mutex
	now  event.AgentNow
	last time.Time
}

// newWorkerSink is the plain stream of a child agent when nobody looks live.
func newWorkerSink(page event.Sink, worker string) event.Sink {
	steps := scout.Sink(page, worker)
	if !event.WantsLiveEvents(page) {
		return steps
	}
	return &workerSink{Sink: steps, page: page, clock: time.Now, now: event.AgentNow{Agent: worker}}
}

func (*workerSink) WantsLiveEvents() bool { return true }

func (s *workerSink) Emit(e event.Event) {
	switch typed := e.(type) {
	case event.ModelStatus:
		s.change(func(now *event.AgentNow) {
			if typed.Phase == event.ModelWaitingFirstToken {
				now.Text = ""
			}
			now.Phase, now.Tokens = typed.Phase, typed.Tokens
		})
		return
	case event.ReasoningDelta:
		s.change(func(now *event.AgentNow) { now.Text = lastText(now.Text + typed.Delta) })
		return
	case event.ToolOutput:
		return // it comes with the step, when that ends
	case event.ToolStarted, event.ToolRejected, event.AnswerEnded:
		s.change(func(now *event.AgentNow) { now.Phase, now.Tokens, now.Text = "", 0, "" })
	}
	s.Sink.Emit(e)
}

// change sends the new state when its phase is another one, or when the last one is old
// enough. What waits goes out with the next one.
func (s *workerSink) change(f func(now *event.AgentNow)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	phase := s.now.Phase
	f(&s.now)
	at := s.clock()
	if s.now.Phase == phase && (phase == "" || at.Sub(s.last) < nowEvery) {
		return
	}
	s.last = at
	s.page.Emit(s.now)
}

// lastText is the end of a long text, from the start of a character.
func lastText(text string) string {
	if len(text) <= nowText {
		return text
	}
	text = text[len(text)-nowText:]
	for text != "" && !utf8.RuneStart(text[0]) {
		text = text[1:]
	}
	return text
}
