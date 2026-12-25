package ui

import (
	"bytes"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
)

// TestEventSinkManyEmitters: the lead and several agents emit at once, and the
// lead's narration and warnings interleave with them (run with -race). Both
// the historical sink and the TTY transcript take every call.
func TestEventSinkManyEmitters(t *testing.T) {
	for _, transcript := range []bool{false, true} {
		t.Run("transcript="+strconv.FormatBool(transcript), func(t *testing.T) {
			var out, errw bytes.Buffer
			opts := EventSinkOptions{Out: &out, Err: &errw, Plain: !transcript, ShowSummary: true}
			if transcript {
				t.Setenv("NO_COLOR", "1")
				resetSticky()
				t.Cleanup(resetSticky)
				opts.Transcript, opts.Width = true, func() int { return 80 }
			}
			sink := NewEventSink(opts)
			t.Cleanup(func() { sink.Emit(event.TurnEnded{}) }) // stops its ticker
			var wg sync.WaitGroup
			for a := 0; a < 5; a++ {
				wg.Add(1)
				go func(a int) {
					defer wg.Done()
					agent := ""
					if a > 0 {
						agent = "a" + strconv.Itoa(a)
					}
					for i := 0; i < 40; i++ {
						id := agent + "c" + strconv.Itoa(i)
						sink.Emit(event.ToolStarted{ID: id, Tool: "read_file", Summary: "read_file a.go", Agent: agent})
						sink.Emit(event.ToolOutput{ID: id, Delta: "line\n", Agent: agent})
						sink.Emit(event.ToolFinished{ID: id, Name: "read_file", OK: true, Meta: "1 line", Duration: time.Millisecond, Agent: agent})
						sink.Emit(event.ModelCall{Agent: agent})
						if a == 0 {
							sink.Narration("working", false)
							sink.WarnLine("· note")
							_, _ = sink.ToolOutput().Write([]byte("x\n"))
						}
					}
				}(a)
			}
			wg.Wait()
		})
	}
}
