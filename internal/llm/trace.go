package llm

import "time"

// CallTrace is the measured shape of one completed model call: the data the
// deeper trajectory (F9) stores. Unknown values stay zero/absent so a caller
// records null rather than inventing a number.
type CallTrace struct {
	Model          string
	StartedAt      time.Time
	Duration       time.Duration
	FirstToken     time.Duration
	Generation     time.Duration
	HaveFirst      bool
	HaveGeneration bool
	Usage          Usage
	// ReasoningText is the provider-returned reasoning content the client kept
	// for this call; empty when the provider returned none.
	ReasoningText string
	// ToolCalls are the provider-returned tool-call blocks, exactly as sent.
	ToolCalls []ToolCall
}

// callTiming collects the stream timing of one model attempt. The clock is
// time.Now; callers treat the values as measurements, never as exact bounds.
type callTiming struct {
	start time.Time
	first time.Time
	last  time.Time
}

func newCallTiming(start time.Time) *callTiming { return &callTiming{start: start} }

// token records one streamed token delta (content, reasoning or tool argument).
func (t *callTiming) token(now time.Time) {
	if t == nil {
		return
	}
	if t.first.IsZero() {
		t.first = now
	}
	t.last = now
}

// finish returns the measured durations of the attempt. A stream that never
// produced a token has no first-token or generation measurement.
func (t *callTiming) finish() (duration, first, generation time.Duration, haveFirst, haveGeneration bool) {
	if t == nil {
		return 0, 0, 0, false, false
	}
	duration = time.Since(t.start)
	if t.first.IsZero() {
		return duration, 0, 0, false, false
	}
	return duration, t.first.Sub(t.start), t.last.Sub(t.first), true, true
}

// traceTiming is the attempt clock shared by completeAttempt and its stream
// reader. A nil clock is disabled and the reader does no clock work.
type traceTiming struct {
	t *callTiming
}

func newTraceTiming(start time.Time, on bool) traceTiming {
	if !on {
		return traceTiming{}
	}
	return traceTiming{t: newCallTiming(start)}
}

func (tt traceTiming) token(now time.Time) { tt.t.token(now) }
