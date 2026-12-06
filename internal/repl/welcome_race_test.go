package repl

import (
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/banner"
	"github.com/SniksaX/Konsolai/internal/welcome"
)

// TestWelcomeFirstPaintAndProbeUpdateShareRows reproduces the welcome race on
// its shared state: the startup goroutine paints the first welcome while a
// probe that finished late repaints through OnUpdate (welcomeState.update).
// Both record the painted row count in welcomeState.rows, so under -race the
// first paint must take the same locks as the update.
func TestWelcomeFirstPaintAndProbeUpdateShareRows(t *testing.T) {
	const rounds = 50
	sink := &syncSink{}
	info := banner.Info{Model: "main-model"}
	st := &welcomeState{
		snap: welcomeSnap{info: info, layout: "split", data: degradedWelcome(info)},
		w:    sink,
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { // the startup goroutine (openWelcome)
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			st.paintFirst(sink)
		}
	}()
	go func() { // the model probe reporting through OnUpdate
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			st.update(welcome.Data{Models: []welcome.Model{{Name: "main-model", Role: "main", Status: welcome.StatusUp}}})
		}
	}()
	wg.Wait()
	st.mu.Lock()
	rows := st.rows
	st.mu.Unlock()
	if rows <= 0 {
		t.Fatalf("rows %d after the paints, want the painted row count", rows)
	}
}
