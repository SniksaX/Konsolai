package agent

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// liveRecorder is an event recorder that opts into the live-visibility stream,
// the way the web page's sink does.
type liveRecorder struct {
	event.Recorder
}

func (l *liveRecorder) WantsLiveEvents() bool { return true }

// agentClock is an injectable clock for the live coalescers: tests advance it
// instead of sleeping.
type agentClock struct{ at time.Time }

func newAgentClock() *agentClock { return &agentClock{at: time.Unix(1_700_000_000, 0)} }

func (c *agentClock) Now() time.Time { return c.at }

func (c *agentClock) Advance(d time.Duration) { c.at = c.at.Add(d) }

// TestLiveVisibilityRequiresSinkOptIn pins the capability gate on the agent
// side: the same run with a sink that does not ask for live events emits exactly
// the historical kinds, so the headless/terminal stream stays unchanged.
func TestLiveVisibilityRequiresSinkOptIn(t *testing.T) {
	plain := &event.Recorder{}
	_, _, err := setupCfg(t, []llm.Message{
		assistant(call("shell-1", "run_shell", `{"cmd":"printf 'quiet\n'"}`)),
		assistant(call("write-1", "write_file", `{"path":"b.txt","content":"hello"}`)),
		assistant(call("finish-1", "finish", `{"summary":"done"}`)),
	}, nil, Config{Sink: plain, Now: newAgentClock().Now, Intent: "act"})
	if err != nil {
		t.Fatalf("agent run: %v", err)
	}
	for _, e := range plain.Events() {
		if event.IsLiveVisibility(e) {
			t.Fatalf("a non-opted-in sink received %T", e)
		}
	}
}

// TestFileChangedFrameCarriesCappedDiffAndNewFileMarker pins the live
// file_changed payload: the relative path, the new-file marker, the line
// deltas, the capped diff with its truncation flags and the original size.
func TestFileChangedFrameCarriesCappedDiffAndNewFileMarker(t *testing.T) {
	// A new file: created, not deleted, all lines added.
	newFile := tools.FileChange{
		Path: "docs/new.md", AfterHash: "a1b2", ExistedBefore: false,
		Diff: "--- a/docs/new.md\n+++ b/docs/new.md\n+one\n+two\n",
	}
	frame := fileChangedEvent(newFile)
	if frame.Path != "docs/new.md" || !frame.IsNew || frame.IsDeleted {
		t.Fatalf("new-file frame %+v", frame)
	}
	if frame.LinesAdded != 2 || frame.LinesRemoved != 0 {
		t.Fatalf("new-file lines +%d -%d, want +2 -0", frame.LinesAdded, frame.LinesRemoved)
	}
	if frame.Diff != newFile.Diff || frame.Truncated || frame.OriginalBytes != len(newFile.Diff) {
		t.Fatalf("new-file diff flags %+v", frame)
	}
	// An edit: not new, lines added and removed.
	edit := fileChangedEvent(tools.FileChange{
		Path: "a.go", AfterHash: "b3", ExistedBefore: true,
		Diff: "--- a/a.go\n+++ b/a.go\n-old\n+new\n+more\n",
	})
	if edit.IsNew || edit.LinesAdded != 2 || edit.LinesRemoved != 1 {
		t.Fatalf("edit frame %+v", edit)
	}
	// An oversized diff is capped on a UTF-8 boundary, marked, and keeps the
	// original byte count.
	var huge strings.Builder
	huge.WriteString("--- a/big.txt\n+++ b/big.txt\n")
	for huge.Len() <= maxFileChangedDiff+16 {
		huge.WriteString("+éééé line\n")
	}
	original := huge.String()
	capped := fileChangedEvent(tools.FileChange{
		Path: "big.txt", ExistedBefore: true, AfterHash: "c4", Diff: original,
	})
	if !capped.Truncated || capped.OriginalBytes != len(original) {
		t.Fatalf("capped flags %+v, want truncated with original %d", capped, len(original))
	}
	if len(capped.Diff) <= maxFileChangedDiff {
		t.Fatalf("capped diff is %d bytes, the truncation marker is missing", len(capped.Diff))
	}
	if !utf8.ValidString(capped.Diff) {
		t.Fatal("capped diff split a UTF-8 rune")
	}
	if !strings.Contains(capped.Diff, "diff truncated") {
		t.Fatalf("capped diff has no truncation marker")
	}
}

// TestFileChangedMasksBeforeTheCut: a secret that the cut goes through no longer
// looks like one, so the mask comes first.
func TestFileChangedMasksBeforeTheCut(t *testing.T) {
	const body = "FAKEFAKEFAKEFAKE"
	kind := "PRIVATE" + " KEY-----"
	var d strings.Builder
	d.WriteString("--- a/k\n+++ b/k\n")
	for d.Len() < maxFileChangedDiff-200 {
		d.WriteString("+line\n")
	}
	d.WriteString("+-----BEGIN " + kind + "\n" + strings.Repeat("+"+body+"\n", 40) + "+-----END " + kind + "\n")
	if got := fileChangedEvent(tools.FileChange{Path: "k", AfterHash: "a", Diff: d.String()}); strings.Contains(got.Diff, body) {
		t.Error("the cut left a part of a private key in the diff")
	}
}

// TestAgentEmitsLiveVisibilityEvents is the end-to-end emission test: a real
// agent run over the scripted model emits model_status before each call, live
// tool_output while the shell runs, and one file_changed after the write, all
// through the typed sink in event order.
func TestAgentEmitsLiveVisibilityEvents(t *testing.T) {
	clock := newAgentClock()
	sink := &liveRecorder{}
	_, _, err := setupCfg(t, []llm.Message{
		assistant(call("shell-1", "run_shell", `{"cmd":"printf 'stream-line\n'"}`)),
		assistant(call("write-1", "write_file", `{"path":"a.txt","content":"hello world"}`)),
		assistant(call("finish-1", "finish", `{"summary":"done"}`)),
	}, nil, Config{Sink: sink, Now: clock.Now, Intent: "act"})
	if err != nil {
		t.Fatalf("agent run: %v", err)
	}

	events := sink.Events()
	indexOf := func(match func(event.Event) bool) int {
		for i, e := range events {
			if match(e) {
				return i
			}
		}
		return -1
	}
	isToolStarted := func(id string) func(event.Event) bool {
		return func(e event.Event) bool {
			started, ok := e.(event.ToolStarted)
			return ok && started.ID == id
		}
	}
	isToolFinished := func(id string) func(event.Event) bool {
		return func(e event.Event) bool {
			finished, ok := e.(event.ToolFinished)
			return ok && finished.ID == id
		}
	}

	// Model status: one waiting_first_token frame before the first model call.
	waiting := indexOf(func(e event.Event) bool {
		status, ok := e.(event.ModelStatus)
		return ok && status.Phase == event.ModelWaitingFirstToken
	})
	if waiting < 0 {
		t.Fatal("no model_status frame was emitted")
	}
	statuses := 0
	for _, e := range events {
		if status, ok := e.(event.ModelStatus); ok && status.Phase == event.ModelWaitingFirstToken {
			statuses++
		}
	}
	if statuses < 2 {
		t.Fatalf("%d waiting_first_token frames, want one per model call", statuses)
	}

	// Live tool output: the shell's bytes arrive between its two tool lines.
	started := indexOf(isToolStarted("shell-1"))
	finished := indexOf(isToolFinished("shell-1"))
	firstOutput := indexOf(func(e event.Event) bool { _, ok := e.(event.ToolOutput); return ok })
	if started < 0 || finished < 0 || firstOutput < 0 {
		t.Fatalf("tool frame indexes started=%d output=%d finished=%d", started, firstOutput, finished)
	}
	if !(started < firstOutput && firstOutput < finished) {
		t.Fatalf("tool_output is not between tool_started and tool_finished: %d/%d/%d", started, firstOutput, finished)
	}
	var streamed strings.Builder
	for _, e := range events {
		if output, ok := e.(event.ToolOutput); ok {
			if output.ID != "shell-1" {
				t.Fatalf("tool_output id %q, want shell-1", output.ID)
			}
			streamed.WriteString(output.Delta)
		}
	}
	if !strings.Contains(streamed.String(), "stream-line") {
		t.Fatalf("live stream %q misses the shell output", streamed.String())
	}

	// File changed: emitted once, after the write's tool lines, with the new
	// file marker and the diff.
	changed := indexOf(func(e event.Event) bool { _, ok := e.(event.FileChanged); return ok })
	writeFinished := indexOf(isToolFinished("write-1"))
	if changed < 0 || writeFinished < 0 || changed < writeFinished {
		t.Fatalf("file_changed index %d, write finished %d", changed, writeFinished)
	}
	frame, ok := events[changed].(event.FileChanged)
	if !ok {
		t.Fatalf("frame %d is %T", changed, events[changed])
	}
	if frame.Path != "a.txt" || !frame.IsNew {
		t.Fatalf("file_changed frame %+v, want a.txt as a new file", frame)
	}
	if !strings.Contains(frame.Diff, "+hello world") || frame.LinesAdded == 0 {
		t.Fatalf("file_changed diff/flags %+v", frame)
	}
	count := 0
	for _, e := range events {
		if _, ok := e.(event.FileChanged); ok {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("%d file_changed frames, want exactly 1", count)
	}
}
