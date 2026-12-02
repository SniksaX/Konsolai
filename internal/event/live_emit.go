package event

import (
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// The coalescers of the v0.8 live-visibility stream. They are pure (the clock is
// injectable, the sink is the only side effect) so a test can advance time
// instead of sleeping. One coalescer belongs to one running tool call; one
// model-status emitter belongs to one running model call.
const (
	// DefaultToolOutputInterval is the coalescing window of live tool output.
	DefaultToolOutputInterval = 50 * time.Millisecond
	// DefaultToolOutputChunk is the chunk size that forces a frame even inside
	// the window, so a fast producer is not held back by the clock.
	DefaultToolOutputChunk = 8 * 1024
	// MaxToolOutputBytes caps the live output of one tool call. After the cap one
	// final frame with Truncated=true is emitted and later deltas are dropped.
	MaxToolOutputBytes = 256 * 1024
	// DefaultModelStatusInterval is the coalescing window of the model status
	// frames: at most one frame per 250 ms.
	DefaultModelStatusInterval = 250 * time.Millisecond
)

// nowFunc returns time.Now unless a test injected another clock.
func nowFunc(now func() time.Time) func() time.Time {
	if now != nil {
		return now
	}
	return time.Now
}

// truncateUTF8 cuts s to at most limit bytes without splitting a rune.
func truncateUTF8(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.ValidString(s[:cut]) {
		cut--
	}
	return s[:cut]
}

// ToolOutputCoalescer batches the live output deltas of one running tool call
// into ToolOutput frames. The first delta is emitted immediately, later deltas
// are coalesced for one interval or one chunk, and the 256 KiB cap ends the
// stream with exactly one Truncated frame. It is safe for concurrent writers
// (a shell's stdout and stderr are read by two goroutines).
type ToolOutputCoalescer struct {
	mu     sync.Mutex
	id     string
	now    func() time.Time
	window time.Duration
	chunk  int
	max    int

	buf      strings.Builder
	bufBytes int
	total    int
	emitted  bool
	last     time.Time
	capped   bool
}

// NewToolOutputCoalescer returns a coalescer for one tool-call id. A nil clock
// keeps time.Now.
func NewToolOutputCoalescer(id string, now func() time.Time) *ToolOutputCoalescer {
	return &ToolOutputCoalescer{
		id: id, now: nowFunc(now),
		window: DefaultToolOutputInterval, chunk: DefaultToolOutputChunk, max: MaxToolOutputBytes,
	}
}

// WithLimits overrides the coalescing window, the forced-frame chunk size and
// the per-tool byte cap. Non-positive values keep the defaults. It is a test
// seam and returns the receiver for chaining.
func (c *ToolOutputCoalescer) WithLimits(window time.Duration, chunk, max int) *ToolOutputCoalescer {
	if c == nil {
		return nil
	}
	if window > 0 {
		c.window = window
	}
	if chunk > 0 {
		c.chunk = chunk
	}
	if max > 0 {
		c.max = max
	}
	return c
}

// Add offers one delta to the coalescer and returns the frames to emit now;
// an empty slice means the delta is buffered. A delta that would cross the cap
// is cut on a UTF-8 boundary, the accepted part is flushed, and one final
// Truncated frame is returned; every later Add is dropped.
func (c *ToolOutputCoalescer) Add(delta string) []ToolOutput {
	if c == nil || delta == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.capped {
		return nil
	}
	var frames []ToolOutput
	if remaining := c.max - c.total; len(delta) > remaining {
		delta = truncateUTF8(delta, remaining)
		c.capped = true
	}
	if delta != "" {
		c.buf.WriteString(delta)
		c.bufBytes += len(delta)
		c.total += len(delta)
	}
	now := c.now()
	if c.bufBytes > 0 && (!c.emitted || c.bufBytes >= c.chunk || now.Sub(c.last) >= c.window) {
		frames = append(frames, ToolOutput{ID: c.id, Delta: c.buf.String()})
		c.buf.Reset()
		c.bufBytes = 0
		c.emitted = true
		c.last = now
	}
	if c.capped {
		frames = append(frames, ToolOutput{ID: c.id, Delta: "", Truncated: true})
	}
	return frames
}

// Flush returns the buffered delta as one final frame (nil when nothing is
// buffered). A capped tool has already sent its Truncated frame, so nothing
// follows it.
func (c *ToolOutputCoalescer) Flush() []ToolOutput {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.capped || c.bufBytes == 0 {
		return nil
	}
	frame := ToolOutput{ID: c.id, Delta: c.buf.String()}
	c.buf.Reset()
	c.bufBytes = 0
	c.emitted = true
	c.last = c.now()
	return []ToolOutput{frame}
}

// Capped reports whether the byte cap was reached (the Truncated frame has been
// returned then).
func (c *ToolOutputCoalescer) Capped() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.capped
}

// ModelStatusEmitter emits the coalesced model_status frames of one running
// model call: it writes them to the sink directly, so a caller only has to call
// Start, Update on progress, and Stop when the call returns. It is safe for a
// concurrent progress callback (the clock and the sink are the only state).
type ModelStatusEmitter struct {
	mu     sync.Mutex
	sink   Sink
	now    func() time.Time
	window time.Duration
	begin  time.Time
	last   time.Time
	phase  string
	tokens int
	dirty  bool
	closed bool
}

// NewModelStatusEmitter returns an emitter for one model call. A nil sink makes
// every method a no-op; a nil clock keeps time.Now.
func NewModelStatusEmitter(sink Sink, now func() time.Time) *ModelStatusEmitter {
	if sink == nil {
		return nil
	}
	return &ModelStatusEmitter{sink: sink, now: nowFunc(now), window: DefaultModelStatusInterval}
}

// WithWindow overrides the coalescing window; a non-positive value keeps the
// default. It is a test seam and returns the receiver for chaining.
func (e *ModelStatusEmitter) WithWindow(window time.Duration) *ModelStatusEmitter {
	if e == nil {
		return nil
	}
	if window > 0 {
		e.window = window
	}
	return e
}

// Start begins one model call and emits the waiting_first_token frame at once.
func (e *ModelStatusEmitter) Start() {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	now := e.now()
	e.begin = now
	e.last = now
	e.phase = ModelWaitingFirstToken
	e.tokens = 0
	e.dirty = false
	e.sink.Emit(ModelStatus{Phase: e.phase, Tokens: 0, ElapsedMS: 0})
}

// Update records the current phase and streamed token count. A frame is
// emitted only when the coalescing window elapsed, so a chatty progress callback
// cannot flood the page.
func (e *ModelStatusEmitter) Update(phase string, tokens int) {
	if e == nil || phase == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	if tokens < 0 {
		tokens = 0
	}
	e.phase = phase
	e.tokens = tokens
	e.dirty = true
	now := e.now()
	if now.Sub(e.last) < e.window {
		return
	}
	e.emitLocked(now)
}

// Stop flushes the last pending state as one final frame (when it changed after
// the last emitted frame) and ignores later updates.
func (e *ModelStatusEmitter) Stop() {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	e.closed = true
	if e.dirty && e.phase != "" {
		e.emitLocked(e.now())
	}
}

// emitLocked writes one frame and clears the pending flag.
func (e *ModelStatusEmitter) emitLocked(now time.Time) {
	elapsed := now.Sub(e.begin).Milliseconds()
	if elapsed < 0 {
		elapsed = 0
	}
	e.sink.Emit(ModelStatus{Phase: e.phase, Tokens: e.tokens, ElapsedMS: elapsed})
	e.last = now
	e.dirty = false
}
