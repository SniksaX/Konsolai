package turn

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/team"
)

// Only so many teams work at a time. The others wait in the order they came, hear it
// once and can be stopped.
func TestTeamSlots(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx := context.Background()
	never := func() { t.Error("a free place, and the team waits") }
	first, err := teamSlot(ctx, 2, never)
	if err != nil {
		t.Fatal(err)
	}
	second, err := teamSlot(ctx, 2, never)
	if err != nil {
		t.Fatal(err)
	}
	stopped, stop := context.WithCancel(ctx)
	heard := 0
	if _, err := teamSlot(stopped, 2, func() { heard++; stop() }); !errors.Is(err, context.Canceled) || heard != 1 {
		t.Errorf("stopped in the line: %v, heard %d times", err, heard)
	}
	waits, order := make(chan struct{}), make(chan int, 2)
	for i := range 2 {
		go func() {
			free, err := teamSlot(ctx, 2, func() { waits <- struct{}{} })
			if err != nil {
				t.Error(err)
			}
			order <- i
			free()
		}()
		<-waits
		time.Sleep(20 * time.Millisecond)
	}
	select {
	case <-order:
		t.Fatal("three teams work, and two may")
	case <-time.After(2 * slotEvery):
	}
	first()
	if a, b := <-order, <-order; a != 0 || b != 1 {
		t.Errorf("the line ended as %d, %d", a, b)
	}
	second()
}

// A team that Konsolai leaves in the line waits for the user, one that the user stops there
// does not.
func TestTeamStopsInTheLine(t *testing.T) {
	for closing, want := range map[bool]string{true: WhyClosed, false: ""} {
		var last team.Board
		req := Request{Team: &TeamRun{Board: func(b team.Board, _ string) { last = b }, Closing: func() bool { return closing }}}
		log := (&Runner{}).beginTeamLog(context.Background(), req, teamTurn{})
		log.queued(team.Card{Name: "app"})
		if last.Line.State != team.RunQueued {
			t.Errorf("%+v", last.Line)
		}
		log.end()
		if last.Line.State != team.RunPaused || last.Line.Why != want {
			t.Errorf("closing %t: %+v", closing, last.Line)
		}
	}
}
