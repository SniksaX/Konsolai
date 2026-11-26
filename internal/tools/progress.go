package tools

import (
	"io"
	"time"
)

// Busy starts a live busy indicator and returns its stop function. It is the
// frontend's spinner: the tools package never draws, and a nil Busy draws
// nothing.
type Busy func(label string) (stop func())

// QuietSink is a Busy that only appears after the output stays silent for a
// while. Tee wraps the writer the shell child writes to; Stop ends the watch.
type QuietSink interface {
	Tee(out io.Writer) io.Writer
	Stop()
}

// Quiet starts a deferred busy indicator. A nil Quiet leaves the output
// untouched and draws nothing.
type Quiet func(label string, silence time.Duration) QuietSink

// DefaultBusy is the no-op busy indicator used when a frontend passes none.
func DefaultBusy(string) func() { return func() {} }

// DefaultQuiet is the pass-through quiet indicator used when a frontend passes
// none: the child output is written, but no spinner is drawn.
func DefaultQuiet(string, time.Duration) QuietSink { return passQuiet{} }

type passQuiet struct{}

func (passQuiet) Tee(out io.Writer) io.Writer { return out }
func (passQuiet) Stop()                       {}
