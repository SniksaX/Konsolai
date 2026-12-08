package ui

import (
	"testing"
	"time"
)

// TestPlainTurnsTheSpinnerOff: with --plain no spinner frame, quiet spinner,
// line clear or cursor escape reaches a terminal; turning it back on paints
// again.
func TestPlainTurnsTheSpinnerOff(t *testing.T) {
	var buf safeBuffer
	restore := TestHook(&buf, true, 2*time.Millisecond, nil)
	defer restore()
	off := SetSpinnerOff(true)
	if !SpinnerOff() {
		t.Fatal("SpinnerOff is false after SetSpinnerOff(true)")
	}
	live := StartLive("thinking")
	live.SetLabel("still thinking")
	q := NewQuiet("waiting", time.Millisecond)
	time.Sleep(20 * time.Millisecond)
	q.Stop()
	live.Stop()
	StartAfter("store", time.Millisecond)()
	ResetDisplay()
	PauseLive()
	ResumeLive()
	if buf.Len() != 0 {
		t.Fatalf("--plain painted %q", buf.String())
	}
	off()
	if SpinnerOff() {
		t.Fatal("restore left the spinner off")
	}
	stop := Start("thinking")
	time.Sleep(10 * time.Millisecond)
	stop()
	if buf.Len() == 0 {
		t.Fatal("the spinner did not paint once --plain was off")
	}
}
