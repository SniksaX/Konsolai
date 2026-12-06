package repl

import (
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/welcome"
)

// stallWriter blocks its first Write until released, which holds a welcome
// update in the middle of its repaint, and records the order of events.
type stallWriter struct {
	mu      sync.Mutex
	events  []string
	stalled chan struct{}
	release chan struct{}
	once    sync.Once
}

func (w *stallWriter) Write(p []byte) (int, error) {
	w.once.Do(func() {
		close(w.stalled)
		<-w.release
	})
	w.note("write")
	return len(p), nil
}

func (w *stallWriter) note(e string) {
	w.mu.Lock()
	w.events = append(w.events, e)
	w.mu.Unlock()
}

func (w *stallWriter) log() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.events...)
}

// Enter submits the line and the REPL freezes the welcome before it runs the
// command. A probe update that is already repainting when the line is submitted
// must finish first: if freeze returned while it was still writing, its cursor
// moves, clear and prompt repaint would land on top of the command's output
// (the /set menu was erased that way).
func TestFreezeWaitsForAnUpdateInFlight(t *testing.T) {
	ui.HoldPrompt(true)
	defer ui.HoldPrompt(false)
	w := &stallWriter{stalled: make(chan struct{}), release: make(chan struct{})}
	s := &welcomeState{w: w, rows: 3}
	s.onRepaint = func() { w.note("repaint") }

	updated := make(chan struct{})
	go func() {
		defer close(updated)
		s.update(welcome.Data{})
	}()
	<-w.stalled // the update is mid-repaint

	frozen := make(chan struct{})
	go func() {
		s.freeze()
		w.note("frozen")
		close(frozen)
	}()
	// Give freeze the chance to return early if it does not wait. A correct
	// freeze is blocked here, so this wait costs nothing but the pause.
	select {
	case <-frozen:
	case <-time.After(100 * time.Millisecond):
	}
	close(w.release)
	<-updated
	<-frozen

	events := w.log()
	last := events[len(events)-1]
	if last != "frozen" {
		t.Fatalf("freeze returned while an update was still painting; events %v", events)
	}
	// After the freeze nothing may paint again.
	s.update(welcome.Data{})
	if got := w.log(); len(got) != len(events) {
		t.Fatalf("a frozen welcome painted again: %v", got[len(events):])
	}
}
