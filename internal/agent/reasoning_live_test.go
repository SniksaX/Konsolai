package agent

import (
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
)

// reasoningSink is a sink that opts into live events.
type reasoningSink struct{ noticeSink }

func (*reasoningSink) WantsLiveEvents() bool { return true }

func (s *reasoningSink) reasoning() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, e := range s.events {
		if r, ok := e.(event.ReasoningDelta); ok {
			out = append(out, r.Delta)
		}
	}
	return out
}

// TestTrackReasoningCoalescesAndMasks: pieces inside one window become one
// frame, the flush sends the rest, the joined text is the whole reasoning, and
// a key split across two pieces is masked.
func TestTrackReasoningCoalescesAndMasks(t *testing.T) {
	clock := time.Unix(0, 0)
	now := func() time.Time { return clock }
	sink := &reasoningSink{}
	on, flush := TrackReasoning(sink, now)
	if on == nil {
		t.Fatal("a live sink got no reasoning callback")
	}
	key := "sk-" + strings.Repeat("Q7", 20)
	on("I will check the config. ")
	for i := 0; i < 20; i++ {
		on("more ")
	}
	on("The key is " + key[:10])
	on(key[10:] + " and then done.")
	clock = clock.Add(time.Second)
	on(" Last thought.")
	flush()
	frames := sink.reasoning()
	if len(frames) < 2 || len(frames) > 4 {
		t.Fatalf("%d reasoning frames, want a few coalesced ones: %q", len(frames), frames)
	}
	joined := strings.Join(frames, "")
	if strings.Contains(joined, key) || !strings.HasPrefix(joined, "I will check the config.") || !strings.HasSuffix(joined, "Last thought.") {
		t.Fatalf("joined reasoning %q", joined)
	}
}

// TestTrackReasoningOffForTerminalSinks: a sink that does not opt in gets no
// callback, so terminal and headless event lists are unchanged.
func TestTrackReasoningOffForTerminalSinks(t *testing.T) {
	on, flush := TrackReasoning(&noticeSink{}, nil)
	flush()
	if on != nil {
		t.Fatal("a terminal sink got a reasoning callback")
	}
}
