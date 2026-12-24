package ui

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// sticky is the block kept under the lines of a turn: running steps, the
// checklist of a plan, the agents, and the live line at its end. Every writer
// erases it first, so it never leaves stray lines.
var sticky struct {
	mu sync.Mutex
	w  io.Writer
	// widths are those of the drawn lines, to know how many rows they take after
	// a resize.
	widths []int
	// partial says that the last output did not end its line.
	partial bool
	hidden  bool // the cursor
}

// liveOwned says that a turn draws its live line, so that no spinner paints.
var liveOwned atomic.Bool

// turnSink is the sink of the running turn, so that a question can end what it
// draws.
var turnSink atomic.Pointer[EventSink]

// asking counts open questions. The live line is not drawn below one.
var asking atomic.Int32

// checking is the command of the last check while it runs.
var checking atomic.Pointer[string]

// stickyRows is how many rows the block takes now. A terminal that gets narrower
// breaks its lines.
func stickyRows() (n int) {
	cols := max(transcriptWidth(), 1)
	for _, w := range sticky.widths {
		n += max(1, (w+cols-1)/cols)
	}
	return n
}

// stickyErase removes the drawn block, if any.
func stickyErase() {
	sticky.mu.Lock()
	defer sticky.mu.Unlock()
	if len(sticky.widths) > 0 && sticky.w != nil {
		text := "\r" + theme.CursorUp(stickyRows()) + theme.ClearBelow
		if sticky.hidden {
			text += showCursor
		}
		fmt.Fprint(sticky.w, text)
	}
	sticky.widths, sticky.hidden = nil, false
}

// stickyDraw draws lines as the block under the cursor. It writes over the old
// block line by line, so that nothing flickers.
func stickyDraw(w io.Writer, lines []string) {
	sticky.mu.Lock()
	defer sticky.mu.Unlock()
	if len(lines) == 0 || promptOwned() || asking.Load() > 0 || sticky.partial {
		return
	}
	var b strings.Builder
	if !sticky.hidden {
		b.WriteString(hideCursor)
	}
	b.WriteByte('\r')
	if len(sticky.widths) > 0 {
		b.WriteString(theme.CursorUp(stickyRows()))
	}
	sticky.w, sticky.widths, sticky.hidden = w, sticky.widths[:0], true
	for _, l := range lines {
		b.WriteString(clearLine + l + "\n")
		sticky.widths = append(sticky.widths, theme.VisibleWidth(l))
	}
	b.WriteString(theme.ClearBelow)
	fmt.Fprint(w, b.String())
}

// wrote notes output of someone else, after which the block can be drawn only
// when the line is complete.
func wrote(p []byte) {
	if text := theme.StripANSI(string(p)); text != "" {
		sticky.mu.Lock()
		sticky.partial = !strings.HasSuffix(text, "\n")
		sticky.mu.Unlock()
	}
}

// aboveSticky runs print, which writes whole lines, above the drawn block. The
// next tick draws the block again.
func aboveSticky(print func()) {
	stickyErase()
	print()
}

// holdLive takes the terminal away from the live line until release is called.
func holdLive() (release func()) {
	HoldPrompt(true)
	stickyErase()
	return func() { HoldPrompt(false) }
}

// tick redraws the live line of a running turn until the turn is over.
func (s *EventSink) tick(stop <-chan struct{}) {
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.mu.Lock()
			s.trAfter()
			s.mu.Unlock()
		}
	}
}

// shownPlan is the plan that the next question is about. The sink gets it as data
// before the question comes as text.
var shownPlan atomic.Pointer[event.Plan]

func setShownPlan(p *event.Plan) { shownPlan.Store(p) }
