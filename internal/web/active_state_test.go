package web

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
)

// newProgressTurn builds the minimal live turn the sink writes progress into.
func newProgressTurn() *liveTurn {
	return &liveTurn{id: "turn-1", session: "session-1", startedAt: time.Now().UTC()}
}

// TestActiveProgressTracksLiveEvents proves the discovery view follows the
// live-visibility events: the model phase/tokens, a started tool with its live
// capped output, and the tool leaving the list when it finishes.
func TestActiveProgressTracksLiveEvents(t *testing.T) {
	turn := newProgressTurn()
	sink := &webSink{turn: turn}

	sink.Emit(event.ToolStarted{ID: "t1", Tool: "run_shell", Summary: "go test ./..."})
	view := turn.view()
	if len(view.RunningTools) != 1 {
		t.Fatalf("running tools %+v, want one", view.RunningTools)
	}
	tool := view.RunningTools[0]
	if tool.ID != "t1" || tool.Tool != "run_shell" || tool.Summary != "go test ./..." || tool.Output != "" || tool.Truncated {
		t.Fatalf("running tool %+v", tool)
	}
	if _, err := time.Parse(time.RFC3339, tool.StartedAt); err != nil {
		t.Fatalf("tool started_at %q: %v", tool.StartedAt, err)
	}
	if view.ModelState.Phase != "waiting_first_token" {
		t.Fatalf("initial model phase %q", view.ModelState.Phase)
	}

	// v0.8.1: the last bytes of a stream are held back until the next chunk or
	// the end so a secret split across chunks is masked; the lines before
	// them are live.
	more := strings.Repeat("ok   github.com/example/pkg  0.01s\n", 4)
	sink.Emit(event.ToolOutput{ID: "t1", Delta: "hello "})
	sink.Emit(event.ToolOutput{ID: "t1", Delta: "world\n" + more})
	sink.Emit(event.ModelStatus{Phase: "thinking", Tokens: 12, ElapsedMS: 40})
	view = turn.view()
	if len(view.RunningTools) != 1 || !strings.HasPrefix(view.RunningTools[0].Output, "hello world\n") ||
		!strings.HasPrefix("hello world\n"+more, view.RunningTools[0].Output) {
		t.Fatalf("live output %+v, want the start of hello world", view.RunningTools)
	}
	if view.ModelState.Phase != "thinking" || view.ModelState.Tokens != 12 {
		t.Fatalf("model state %+v in %+v", view.ModelState, view)
	}

	// Live output above the snapshot cap is truncated with the visible marker.
	sink.Emit(event.ToolOutput{ID: "t1", Delta: strings.Repeat("x", runningOutputCap+64), Truncated: true})
	view = turn.view()
	if !view.RunningTools[0].Truncated {
		t.Fatal("capped live output is not marked truncated")
	}
	if len(view.RunningTools[0].Output) > runningOutputCap+len("\n[output truncated]")+8 {
		t.Fatalf("live output not capped: %d bytes", len(view.RunningTools[0].Output))
	}

	sink.Emit(event.ToolFinished{ID: "t1", OK: true})
	view = turn.view()
	if view.RunningTools == nil || len(view.RunningTools) != 0 {
		t.Fatalf("running tools after finish %+v, want empty list", view.RunningTools)
	}
}

// TestActiveProgressConcurrentReadsAndWrites runs a turn's live updates against
// concurrent discovery reads: the immutable snapshots keep every read
// consistent (and the race detector clean).
func TestActiveProgressConcurrentReadsAndWrites(t *testing.T) {
	turn := newProgressTurn()
	sink := &webSink{turn: turn}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			sink.Emit(event.ToolOutput{ID: "t1", Delta: "x"})
			if i == 0 {
				sink.Emit(event.ToolStarted{ID: "t1", Tool: "run_shell", Summary: "run"})
			}
			sink.Emit(event.ModelStatus{Phase: "streaming", Tokens: i})
		}
		sink.Emit(event.ToolFinished{ID: "t1"})
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			view := turn.view()
			if view.Status != "running" {
				t.Errorf("view status %q", view.Status)
				return
			}
			if view.RunningTools == nil {
				t.Errorf("running tools nil, want a list")
				return
			}
		}
	}()
	wg.Wait()
}
