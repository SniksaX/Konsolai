package turn

import (
	"sync"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/team"
)

const (
	// nowEvery is the shortest time between two states of one worker in the same phase.
	nowEvery = 500 * time.Millisecond
	// nowText is how many bytes of the newest thoughts a state has.
	nowText = 6000
)

// slow are the tools that can take minutes, so the page says since when they run.
var slow = map[string]string{"run_shell": event.NowCommand, "see_page": event.NowPage}

// memberSink is the stream of one member of a team. Its steps go out as they are. What it
// thinks and writes goes out as event.AgentNow, one small state again and again, because
// many workers with every piece of text would push the steps out of the stream.
type memberSink struct {
	event.Sink // the steps
	page       event.Sink
	// lead says that the page also gets each piece, as in a turn without a team.
	lead  bool
	clock func() time.Time

	mu   sync.Mutex
	now  event.AgentNow
	last time.Time
}

// newMemberSink is the plain stream of a turn or a child agent when nobody looks live.
func newMemberSink(page event.Sink, member string) event.Sink {
	lead := member == team.LeadName
	steps := page
	if !lead {
		steps = scout.Sink(page, member)
	}
	if !event.WantsLiveEvents(page) {
		return steps
	}
	return &memberSink{Sink: steps, page: page, lead: lead, clock: time.Now, now: event.AgentNow{Agent: member}}
}

func (*memberSink) WantsLiveEvents() bool { return true }

func (s *memberSink) Emit(e event.Event) {
	switch typed := e.(type) {
	case event.ModelStatus:
		s.change(func(now *event.AgentNow) {
			if typed.Phase == event.ModelWaitingFirstToken {
				now.Text = ""
			}
			now.Phase, now.Tokens, now.Since = typed.Phase, typed.Tokens, 0
		})
		if !s.lead {
			return
		}
	case event.ReasoningDelta:
		s.change(func(now *event.AgentNow) { now.Text = lastText(now.Text + typed.Delta) })
		if !s.lead {
			return
		}
	case event.ToolOutput:
		if !s.lead {
			return // it comes with the step, when that ends
		}
	case event.ToolStarted:
		phase, text, since := slow[typed.Tool], "", int64(0)
		if typed.Skipped != "" {
			phase = ""
		}
		if phase != "" {
			since = s.clock().UnixMilli()
		}
		if phase == event.NowCommand {
			text = lastText(redact.String(typed.Args))
		}
		s.change(func(now *event.AgentNow) { now.Phase, now.Tokens, now.Text, now.Since = phase, 0, text, since })
	case event.ToolFinished, event.ToolRejected, event.AnswerEnded:
		s.change(func(now *event.AgentNow) { now.Phase, now.Tokens, now.Text, now.Since = "", 0, "", 0 })
	}
	s.Sink.Emit(e)
}

// change sends the new state when its phase is another one, or when the last one is old
// enough. What waits goes out with the next one.
func (s *memberSink) change(f func(now *event.AgentNow)) {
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
