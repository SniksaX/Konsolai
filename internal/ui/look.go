package ui

import (
	"io"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// The look is how a color terminal on stdout is drawn: one line per action,
// frames around questions, and a live line while a turn runs. --plain,
// NO_COLOR, TERM=dumb and a pipe do not have it and keep the historical bytes.

const (
	// lookMax is the widest content of the look.
	lookMax = 100
	// lookFrame is the narrowest terminal that still gets a frame.
	lookFrame = 48
	// lookMiddle is the narrowest terminal with a middle column.
	lookMiddle = 80
)

// lookForced is 0 for the terminal's own answer, else 1 for off and 2 for on.
var lookForced atomic.Int32

// Look reports whether the terminal gets the look.
func Look() bool {
	switch lookForced.Load() {
	case 1:
		return false
	case 2:
		return true
	}
	return TranscriptEnabled(theme.Plain())
}

// SetLook answers Look in tests, whatever stdout is.
func SetLook(on bool) (restore func()) {
	n := int32(1)
	if on {
		n = 2
	}
	prev := lookForced.Swap(n)
	return func() { lookForced.Store(prev) }
}

// LookWidth is the width of the look now: that of the terminal, at most 100.
func LookWidth() int {
	return min(max(theme.TermWidth(), 20), lookMax)
}

// BoxHooks are the parts of an input box that a question or a background notice
// needs. The editor installs them.
type BoxHooks struct {
	// Erase removes the box of the line that was just read.
	Erase func(line string)
	// Above prints whole lines above the box and draws the box again, with what
	// was typed. When there is no box it runs print instead, and no box opens
	// before that is done. It reports whether the box took the lines.
	Above func(text string, print func()) bool
}

var (
	boxMu sync.Mutex
	box   BoxHooks
)

// SetBoxHooks installs the hooks and returns a func that removes them.
func SetBoxHooks(h BoxHooks) (restore func()) {
	boxMu.Lock()
	prev := box
	box = h
	boxMu.Unlock()
	return func() {
		boxMu.Lock()
		box = prev
		boxMu.Unlock()
	}
}

func boxHooks() BoxHooks {
	boxMu.Lock()
	defer boxMu.Unlock()
	return box
}

// noted counts the notices that went above an input box.
var noted atomic.Int64

// late holds notices that came while a question waited for one key: they would
// break its frame.
var late struct {
	mu   sync.Mutex
	open int
	text []string
	w    io.Writer
}

// BackgroundWriter is w for lines that come at any time, such as a notice of
// the memory. In the look they go above the input box or the live line. Else
// they are written as they come.
func BackgroundWriter(w io.Writer) io.Writer { return backgroundWriter{w} }

type backgroundWriter struct{ w io.Writer }

func (b backgroundWriter) Write(p []byte) (int, error) {
	if !Look() {
		return b.w.Write(p)
	}
	text := strings.TrimRight(string(p), "\n")
	if above := boxHooks().Above; above == nil {
		WriteNotice(b.w, text)
	} else if !holdNotice(b.w, text) && above(text, func() { WriteNotice(b.w, text) }) {
		noted.Add(1)
	}
	return len(p), nil
}

// WriteNotice prints a notice where no input box is open.
func WriteNotice(w io.Writer, text string) {
	if !holdNotice(w, text) {
		aboveTurn(w, text)
	}
}

// holdNotice keeps a notice for later when a question is open that it would
// break. It reports whether it did.
func holdNotice(w io.Writer, text string) bool {
	late.mu.Lock()
	defer late.mu.Unlock()
	if late.open > 0 {
		late.text, late.w = append(late.text, text), w
	}
	return late.open > 0
}

// aboveTurn prints a notice above what a running turn draws.
func aboveTurn(w io.Writer, text string) {
	s := turnSink.Load()
	if s == nil {
		aboveSticky(func() { _, _ = io.WriteString(w, text+"\n") })
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trBefore("notice")
	_, _ = io.WriteString(w, text+"\n")
	s.trAfter()
}

// holdNotices keeps notices back until release is called.
func holdNotices() (release func()) {
	late.mu.Lock()
	late.open++
	late.mu.Unlock()
	return func() {
		late.mu.Lock()
		late.open--
		text, w := late.text, late.w
		if late.open == 0 {
			late.text = nil
		} else {
			text = nil
		}
		late.mu.Unlock()
		for _, t := range text {
			aboveTurn(w, t)
		}
	}
}
