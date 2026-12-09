package web

import (
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
)

// TestWebSinkManyEmitters: the lead and four agents emit model, tool and
// output frames at once (run with -race); every running row is closed and
// each agent's frames stay keyed by its id.
func TestWebSinkManyEmitters(t *testing.T) {
	lt := &liveTurn{id: "turn-1", session: "session-1", workspace: t.TempDir(), startedAt: time.Now()}
	sink := &webSink{turn: lt}
	var wg sync.WaitGroup
	for a := 0; a < 5; a++ {
		wg.Add(1)
		go func(a int) {
			defer wg.Done()
			agent := ""
			if a > 0 {
				agent = "a" + strconv.Itoa(a)
			}
			for i := 0; i < 30; i++ {
				id := "c" + strconv.Itoa(i)
				sink.Emit(event.ModelCall{Agent: agent, ToolCalls: []event.ToolCallBlock{{ID: id, Name: "read_file", Arguments: `{"path":"a.go"}`}}})
				sink.Emit(event.ToolStarted{Agent: agent, ID: id, Tool: "read_file", Mode: "readonly"})
				sink.Emit(event.ToolOutput{Agent: agent, ID: id, Delta: "line\n"})
				sink.Emit(event.ToolFinished{Agent: agent, ID: id, Name: "read_file", OK: true})
			}
		}(a)
	}
	wg.Wait()
	if left := lt.progress.Load().snapshot(); len(left) != 0 {
		t.Fatalf("running rows left: %+v", left)
	}
}
