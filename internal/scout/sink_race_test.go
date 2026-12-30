package scout

import (
	"strconv"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
)

// liveRecorder is a parent that renders live frames.
type liveRecorder struct{ event.Recorder }

func (*liveRecorder) WantsLiveEvents() bool { return true }

// TestScoutSinksForwardConcurrently: several scouts forward their frames to
// one parent at the same time (run with -race); every frame arrives tagged
// with its scout and each scout keeps its own answer.
func TestScoutSinksForwardConcurrently(t *testing.T) {
	parent := &liveRecorder{}
	var wg sync.WaitGroup
	sinks := make([]*sink, 4)
	for i := range sinks {
		sinks[i] = newSink(parent, "a"+strconv.Itoa(i+1))
	}
	for i, s := range sinks {
		wg.Add(1)
		go func(i int, s *sink) {
			defer wg.Done()
			for n := 0; n < 50; n++ {
				id := "c" + strconv.Itoa(n)
				s.Emit(event.ToolStarted{ID: id, Tool: "read_file"})
				s.Emit(event.ToolOutput{ID: id, Delta: "x"})
				s.Emit(event.ToolFinished{ID: id, OK: true})
				s.Emit(event.ModelCall{})
				s.Emit(event.ModelRetry{})
				s.Emit(event.AnswerEnded{Text: "answer " + strconv.Itoa(i)})
				_ = s.Answer()
			}
		}(i, s)
	}
	wg.Wait()
	counts := map[string]int{}
	for _, e := range parent.Events() {
		switch typed := e.(type) {
		case event.ToolStarted:
			counts[typed.Agent]++
		case event.ToolOutput:
			counts[typed.Agent]++
		case event.ToolFinished:
			counts[typed.Agent]++
		case event.ModelCall:
			counts[typed.Agent]++
		case event.ModelRetry:
			counts[typed.Agent]++
		case event.AnswerEnded:
			t.Fatal("a scout answer reached the parent")
		}
	}
	for i, s := range sinks {
		if got := counts[s.id]; got != 250 {
			t.Fatalf("%s forwarded %d frames, want 250", s.id, got)
		}
		if s.Answer() != "answer "+strconv.Itoa(i) {
			t.Fatalf("%s answer %q", s.id, s.Answer())
		}
	}
}
