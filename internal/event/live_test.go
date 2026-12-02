package event

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// fakeClock is an injectable clock: the coalescers never sleep in a test.
type fakeClock struct{ at time.Time }

func newFakeClock() *fakeClock {
	return &fakeClock{at: time.Unix(1_700_000_000, 0)}
}

func (c *fakeClock) Now() time.Time { return c.at }

func (c *fakeClock) Advance(d time.Duration) { c.at = c.at.Add(d) }

// drainToolOutputs flattens the deltas of every frame.
func drainToolOutputs(frames [][]ToolOutput) (deltas []string, truncated int) {
	for _, batch := range frames {
		for _, frame := range batch {
			if frame.Truncated {
				truncated++
				continue
			}
			if frame.Delta != "" {
				deltas = append(deltas, frame.Delta)
			}
		}
	}
	return deltas, truncated
}

// TestToolOutputCoalescing pins the emission policy: the first delta is
// immediate, later deltas coalesce for one window or one chunk, the order is
// preserved, and Flush delivers the tail. The clock is advanced by the test;
// there are no sleeps.
func TestToolOutputCoalescing(t *testing.T) {
	clock := newFakeClock()
	c := NewToolOutputCoalescer("call-1", clock.Now)
	if got := c.Add("a"); len(got) != 1 || got[0].Delta != "a" || got[0].ID != "call-1" {
		t.Fatalf("first delta frames %+v, want one immediate frame", got)
	}
	if got := c.Add("b"); len(got) != 0 {
		t.Fatalf("delta inside the window emitted %+v, want buffered", got)
	}
	if got := c.Add("c"); len(got) != 0 {
		t.Fatalf("delta inside the window emitted %+v, want buffered", got)
	}
	clock.Advance(DefaultToolOutputInterval)
	if got := c.Add("d"); len(got) != 1 || got[0].Delta != "bcd" {
		t.Fatalf("window frame %+v, want coalesced bcd", got)
	}
	// A chunk-sized delta forces a frame even inside the window.
	chunk := strings.Repeat("x", DefaultToolOutputChunk)
	got := c.Add(chunk)
	if len(got) != 1 || got[0].Delta != chunk {
		t.Fatalf("chunk frame %d bytes, want one %d-byte frame", len(got), len(chunk))
	}
	// The tail is delivered by Flush, once.
	if got := c.Add("tail"); len(got) != 0 {
		t.Fatalf("tail emitted %+v, want buffered", got)
	}
	flush := c.Flush()
	if len(flush) != 1 || flush[0].Delta != "tail" {
		t.Fatalf("flush %+v, want the buffered tail", flush)
	}
	if got := c.Flush(); len(got) != 0 {
		t.Fatalf("second flush emitted %+v, want nothing", got)
	}
}

// TestToolOutputCapAndTruncated pins the 256 KiB cap: the accepted bytes never
// exceed the cap, exactly one Truncated frame closes the stream, it is the last
// frame, and later deltas are dropped.
func TestToolOutputCapAndTruncated(t *testing.T) {
	clock := newFakeClock()
	c := NewToolOutputCoalescer("call-cap", clock.Now).WithLimits(time.Second, 1<<20, 10)
	var batches [][]ToolOutput
	batches = append(batches, c.Add("0123456789ABCDEF"))
	if !c.Capped() {
		t.Fatal("the coalescer did not report the cap")
	}
	if got := c.Add("more"); len(got) != 0 {
		t.Fatalf("delta after the cap emitted %+v, want dropped", got)
	}
	if got := c.Flush(); len(got) != 0 {
		t.Fatalf("flush after the cap emitted %+v, want nothing", got)
	}
	all, truncated := drainToolOutputs(batches)
	if got := strings.Join(all, ""); got != "0123456789" {
		t.Fatalf("accepted output %q, want the first 10 bytes exactly", got)
	}
	if truncated != 1 {
		t.Fatalf("%d Truncated frames, want exactly 1", truncated)
	}
	last := batches[0][len(batches[0])-1]
	if !last.Truncated || last.Delta != "" {
		t.Fatalf("final frame %+v, want the single empty Truncated frame", last)
	}

	// The default cap is the documented 256 KiB and is enforced on the whole
	// stream even when the deltas arrive in small pieces.
	big := NewToolOutputCoalescer("call-big", clock.Now)
	total := 0
	frames := 0
	for total < MaxToolOutputBytes+4096 {
		clock.Advance(DefaultToolOutputInterval)
		batches := big.Add(strings.Repeat("z", 1024))
		total += 1024
		frames += len(batches)
		if big.Capped() {
			break
		}
	}
	if total <= MaxToolOutputBytes {
		t.Fatalf("the test did not cross the cap: %d bytes", total)
	}
	if !big.Capped() {
		t.Fatal("the default coalescer did not cap at 256 KiB")
	}
	if frames == 0 {
		t.Fatal("the default coalescer emitted no frame")
	}
}

// TestModelStatusPhasesAndCoalescing pins the model status policy: the start is
// one waiting_first_token frame, progress is coalesced to at most one frame per
// window, the phases map to thinking/streaming, Stop flushes the last state, and
// the elapsed time is measured from the call start on the injected clock.
func TestModelStatusPhasesAndCoalescing(t *testing.T) {
	clock := newFakeClock()
	sink := &Recorder{}
	emitter := NewModelStatusEmitter(sink, clock.Now)
	emitter.Start()
	statuses := func() []ModelStatus {
		var out []ModelStatus
		for _, e := range sink.Events() {
			if s, ok := e.(ModelStatus); ok {
				out = append(out, s)
			}
		}
		return out
	}
	if got := statuses(); len(got) != 1 || got[0].Phase != ModelWaitingFirstToken || got[0].Tokens != 0 || got[0].ElapsedMS != 0 {
		t.Fatalf("start statuses %+v, want one waiting_first_token frame", got)
	}
	emitter.Update(ModelThinking, 3)
	if got := statuses(); len(got) != 1 {
		t.Fatalf("progress inside the window emitted %+v, want coalesced", got)
	}
	clock.Advance(DefaultModelStatusInterval)
	emitter.Update(ModelStreaming, 12)
	got := statuses()
	if len(got) != 2 || got[1].Phase != ModelStreaming || got[1].Tokens != 12 {
		t.Fatalf("streaming statuses %+v, want phase streaming tokens 12", got)
	}
	if got[1].ElapsedMS != DefaultModelStatusInterval.Milliseconds() {
		t.Fatalf("streaming elapsed %d ms, want %d", got[1].ElapsedMS, DefaultModelStatusInterval.Milliseconds())
	}
	emitter.Update(ModelStreaming, 20)
	clock.Advance(10 * time.Millisecond)
	emitter.Stop()
	got = statuses()
	lastStatus := got[len(got)-1]
	if len(got) != 3 || lastStatus.Tokens != 20 || lastStatus.ElapsedMS != (DefaultModelStatusInterval+10*time.Millisecond).Milliseconds() {
		t.Fatalf("stop statuses %+v, want one final frame with the last tokens", got)
	}
	emitter.Update(ModelStreaming, 99)
	emitter.Start()
	if got = statuses(); len(got) != 3 {
		t.Fatalf("events after Stop changed the stream: %+v", got)
	}

	// A nil sink or clock must not panic; the nil-sink emitter is a no-op.
	var nilEmitter *ModelStatusEmitter
	nilEmitter.Start()
	nilEmitter.Update(ModelThinking, 1)
	nilEmitter.Stop()
	if NewModelStatusEmitter(nil, nil) != nil {
		t.Fatal("a nil sink returned a live emitter")
	}
}

// liveOptInSink is a recorder that opts into the live stream.
type liveOptInSink struct{ Recorder }

func (s *liveOptInSink) WantsLiveEvents() bool { return true }

// TestWantsLiveEventsRequiresOptIn pins the capability gate: the terminal-style
// sink (no method) is not sent the live kinds, the page-style sink is, and a nil
// sink is never live.
func TestWantsLiveEventsRequiresOptIn(t *testing.T) {
	if WantsLiveEvents(nil) {
		t.Fatal("nil sink wants live events")
	}
	if WantsLiveEvents(&Recorder{}) {
		t.Fatal("a plain recorder wants live events")
	}
	if !WantsLiveEvents(&liveOptInSink{}) {
		t.Fatal("an opted-in sink does not want live events")
	}
}

// TestLiveEventWireShapes pins the contract JSON of the three live-visibility
// events and the round trip: the frames a page receives are version-stamped and
// carry exactly the documented keys; the terminal-sink predicate recognizes
// exactly them.
func TestLiveEventWireShapes(t *testing.T) {
	cases := []struct {
		name string
		e    Event
		want []string
	}{
		{"model_status", ModelStatus{Phase: ModelStreaming, Tokens: 12, ElapsedMS: 250},
			[]string{`"type":"model_status"`, `"phase":"streaming"`, `"tokens":12`, `"elapsed_ms":250`}},
		{"tool_output", ToolOutput{ID: "call-1", Delta: "live", Truncated: false},
			[]string{`"type":"tool_output"`, `"id":"call-1"`, `"delta":"live"`, `"truncated":false`}},
		{"file_changed", FileChanged{Path: "a.txt", IsNew: true, LinesAdded: 2, LinesRemoved: 1,
			Diff: "diff", Truncated: true, OriginalBytes: 99},
			[]string{`"type":"file_changed"`, `"path":"a.txt"`, `"is_new":true`, `"is_deleted":false`,
				`"lines_added":2`, `"lines_removed":1`, `"diff":"diff"`, `"truncated":true`, `"original_bytes":99`}},
	}
	for _, tc := range cases {
		raw, err := Marshal(tc.e)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		for _, want := range tc.want {
			if !strings.Contains(string(raw), want) {
				t.Fatalf("%s wire %s misses %s", tc.name, raw, want)
			}
		}
		// The historical FileChanged fields never appear on a published frame.
		if tc.name == "file_changed" && (strings.Contains(string(raw), `"kind"`) ||
			strings.Contains(string(raw), `"additions"`) || strings.Contains(string(raw), `"deletions"`)) {
			t.Fatalf("%s wire carries the historical fields: %s", tc.name, raw)
		}
		decoded, err := Unmarshal(raw)
		if err != nil {
			t.Fatalf("%s: unmarshal: %v", tc.name, err)
		}
		if Type(decoded) != Type(tc.e) {
			t.Fatalf("%s: decoded type %q", tc.name, Type(decoded))
		}
		var env struct {
			Version int `json:"version"`
		}
		if err := json.Unmarshal(raw, &env); err != nil || env.Version != Version {
			t.Fatalf("%s: version %d err=%v", tc.name, env.Version, err)
		}
		if !IsLiveVisibility(tc.e) {
			t.Fatalf("%s is not reported as a live-visibility event", tc.name)
		}
	}
	if IsLiveVisibility(Notice{Text: "x"}) {
		t.Fatal("a notice is reported as a live-visibility event")
	}
	if IsLiveVisibility(nil) {
		t.Fatal("nil is reported as a live-visibility event")
	}
}
