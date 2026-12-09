package event

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// PlanEventSink is an optional capability: a frontend that renders its own
// prompt asks for the plan data (and the matching ConfirmRequired) instead of
// letting the terminal sink draw it. The terminal sink never wants them.
type PlanEventSink interface {
	WantsPlanEvents() bool
}

// WantsPlanEvents reports whether s opted into PlanShown/ConfirmRequired.
func WantsPlanEvents(s Sink) bool {
	if s == nil {
		return false
	}
	if c, ok := s.(PlanEventSink); ok {
		return c.WantsPlanEvents()
	}
	return false
}

// Sink consumes one typed event stream. Implementations must be safe for
// several emitting goroutines at once: the lead and each of its agents emit
// from their own goroutine. Events of one goroutine keep their order; events
// of different goroutines may interleave, and frames carry Agent to tell them
// apart.
type Sink interface {
	Emit(Event)
}

// Recorder is a test-support Sink that keeps every event in order.
type Recorder struct {
	mu     sync.Mutex
	events []Event
}

// Emit appends the event.
func (r *Recorder) Emit(e Event) {
	if r == nil || e == nil {
		return
	}
	r.mu.Lock()
	r.events = append(r.events, e)
	r.mu.Unlock()
}

// Events returns a copy of the recorded stream.
func (r *Recorder) Events() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Event(nil), r.events...)
}

// Reset drops every recorded event.
func (r *Recorder) Reset() {
	r.mu.Lock()
	r.events = nil
	r.mu.Unlock()
}

// Fanout sends each event to every sink in order. Nil sinks are skipped.
type Fanout []Sink

// Emit fans out one event.
func (f Fanout) Emit(e Event) {
	for _, sink := range f {
		if sink != nil {
			sink.Emit(e)
		}
	}
}

// JSONLines writes one version-stamped JSON object per line and keeps the
// first write error for the caller to inspect.
type JSONLines struct {
	mu  sync.Mutex
	w   io.Writer
	err error
	n   int
}

// NewJSONLines returns a JSON-lines sink writing to w (io.Discard when nil).
func NewJSONLines(w io.Writer) *JSONLines {
	if w == nil {
		w = io.Discard
	}
	return &JSONLines{w: w}
}

// Emit encodes and writes the event as one line.
func (s *JSONLines) Emit(e Event) {
	if s == nil {
		return
	}
	if e == nil {
		s.record(errors.Join(s.Err(), ErrNilEvent))
		return
	}
	line, err := Marshal(e)
	if err != nil {
		s.record(err)
		return
	}
	line = append(line, '\n')
	s.mu.Lock()
	if s.err == nil {
		if _, werr := s.w.Write(line); werr != nil {
			s.err = fmt.Errorf("event: write json line: %w", werr)
		} else {
			s.n++
		}
	}
	s.mu.Unlock()
}

func (s *JSONLines) record(err error) {
	if err == nil {
		return
	}
	s.mu.Lock()
	if s.err == nil {
		s.err = err
	}
	s.mu.Unlock()
}

// Err returns the first write or encode error, if any.
func (s *JSONLines) Err() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Count returns how many events were written successfully.
func (s *JSONLines) Count() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.n
}

// DecodeLines parses the output of a JSONLines sink back into events.
func DecodeLines(r io.Reader) ([]Event, error) {
	dec := json.NewDecoder(r)
	var out []Event
	for {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			if errors.Is(err, io.EOF) {
				return out, nil
			}
			return out, fmt.Errorf("event: decode line: %w", err)
		}
		e, err := Unmarshal(raw)
		if err != nil {
			return out, err
		}
		out = append(out, e)
	}
}
