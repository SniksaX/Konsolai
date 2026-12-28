package ui

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
)

func TestSpinnerFramesOnFakeTTY(t *testing.T) {
	var buf safeBuffer
	restore := TestHook(&buf, true, 5*time.Millisecond, nil)
	defer restore()
	stop := Start("thinking")
	time.Sleep(20 * time.Millisecond)
	stop()
	got := buf.String()
	if !strings.Contains(got, hideCursor) {
		t.Fatalf("missing hide cursor: %q", got)
	}
	if !strings.Contains(got, "thinking") {
		t.Fatalf("missing label: %q", got)
	}
	found := false
	for _, f := range braille {
		if strings.Contains(got, f) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("missing braille: %q", got)
	}
	if !strings.Contains(got, showCursor) {
		t.Fatalf("missing show cursor: %q", got)
	}
}

func TestSpinnerSkippedWhenNotTTY(t *testing.T) {
	var buf safeBuffer
	restore := TestHook(&buf, false, 5*time.Millisecond, nil)
	defer restore()
	stop := Start("thinking")
	time.Sleep(15 * time.Millisecond)
	stop()
	if buf.Len() != 0 {
		t.Fatalf("wrote %q", buf.String())
	}
}

func TestSpinnerElapsedAfter1s(t *testing.T) {
	var buf safeBuffer
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var now atomic.Pointer[time.Time]
	now.Store(&base)
	restore := TestHook(&buf, true, 5*time.Millisecond, func() time.Time { return *now.Load() })
	defer restore()
	stop := Start("working")
	time.Sleep(8 * time.Millisecond)
	later := base.Add(1500 * time.Millisecond)
	now.Store(&later)
	time.Sleep(12 * time.Millisecond)
	stop()
	if !strings.Contains(buf.String(), "1.5s") {
		t.Fatalf("missing elapsed: %q", buf.String())
	}
}

func TestStartAfterDelay(t *testing.T) {
	var buf safeBuffer
	restore := TestHook(&buf, true, 5*time.Millisecond, nil)
	defer restore()
	stop := StartAfter("loading memory", 30*time.Millisecond)
	time.Sleep(10 * time.Millisecond)
	if strings.Contains(buf.String(), "loading memory") {
		stop()
		t.Fatal("showed before delay")
	}
	time.Sleep(40 * time.Millisecond)
	stop()
	if !strings.Contains(buf.String(), "loading memory") {
		t.Fatalf("missing after delay: %q", buf.String())
	}
}

// waitForLabel waits with an explicit condition instead of assuming a sleep
// length: the quiet watch runs on its own goroutine, so the assertion must be
// about the observed bytes, not the wall clock.
func waitForLabel(t *testing.T, buf *safeBuffer, label string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(buf.String(), label) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q: %q", label, buf.String())
}

func TestQuietStartsAfterSilenceAndRestarts(t *testing.T) {
	var buf safeBuffer
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	now := base
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}
	restore := TestHook(&buf, true, 5*time.Millisecond, func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	})
	defer restore()
	q := NewQuiet("running", 20*time.Millisecond)
	defer q.Stop()

	// The injected clock only moves when this test moves it, so a starved
	// goroutine can never turn the assertion "no spinner after output" into a
	// legitimate restart before the check.
	advance(25 * time.Millisecond)
	waitForLabel(t, &buf, "running")
	if _, err := q.Write([]byte("out")); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if strings.Contains(buf.String(), "running") {
		t.Fatalf("still spinning after output: %q", buf.String())
	}
	advance(25 * time.Millisecond)
	waitForLabel(t, &buf, "running")
}

func TestQuietClearedBeforeForwardedOutput(t *testing.T) {
	var buf safeBuffer
	restore := TestHook(&buf, true, time.Millisecond, nil)
	defer restore()
	q := NewQuiet("running", 5*time.Millisecond)
	time.Sleep(20 * time.Millisecond)
	if _, err := q.Tee(&buf).Write([]byte("hello\nworld\n")); err != nil {
		t.Fatal(err)
	}
	q.Stop()
	for _, line := range committedLines(buf.String()) {
		for _, f := range braille {
			if strings.HasPrefix(strings.TrimLeft(line, " "), f) {
				t.Fatalf("output line starts with spinner %q in %q (raw %q)", f, line, buf.String())
			}
		}
	}
	if !strings.Contains(buf.String(), "hello") {
		t.Fatalf("missing output: %q", buf.String())
	}
}

// slowWriter takes longer than the silence after which the spinner starts, as a
// terminal that is stopped does.
type slowWriter struct {
	*safeBuffer
	during string
}

func (w *slowWriter) Write(p []byte) (int, error) {
	before := w.String()
	time.Sleep(50 * time.Millisecond)
	w.during = strings.TrimPrefix(w.String(), before)
	return w.safeBuffer.Write(p)
}

func TestNoSpinnerWhileOutputIsWritten(t *testing.T) {
	var buf safeBuffer
	restore := TestHook(&buf, true, time.Millisecond, nil)
	defer restore()
	q := NewQuiet("running", 5*time.Millisecond)
	defer q.Stop()
	waitForLabel(t, &buf, "running")
	w := &slowWriter{safeBuffer: &buf}
	if n, err := q.Tee(w).Write([]byte("hello\n")); n != 6 || err != nil {
		t.Fatal(n, err)
	}
	if w.during != "" {
		t.Errorf("the spinner wrote %q", w.during)
	}
}

func committedLines(s string) []string {
	var cur []byte
	var lines []string
	for i := 0; i < len(s); i++ {
		if s[i] == '\033' {
			j := i + 1
			for j < len(s) && (s[j] < 'A' || s[j] > 'Z') && (s[j] < 'a' || s[j] > 'z') {
				j++
			}
			if j < len(s) && s[j] == 'K' {
				cur = cur[:0]
			}
			if j < len(s) {
				i = j
			}
			continue
		}
		if s[i] == '\r' {
			cur = cur[:0]
			continue
		}
		if s[i] == '\n' {
			lines = append(lines, string(cur))
			cur = cur[:0]
			continue
		}
		cur = append(cur, s[i])
	}
	if len(cur) > 0 {
		lines = append(lines, string(cur))
	}
	return lines
}

func TestLiveSetLabel(t *testing.T) {
	var buf safeBuffer
	restore := TestHook(&buf, true, 5*time.Millisecond, nil)
	defer restore()
	live := StartLive("thinking")
	time.Sleep(12 * time.Millisecond)
	live.SetLabel("writing · 300 tok")
	time.Sleep(12 * time.Millisecond)
	live.Stop()
	got := buf.String()
	if !strings.Contains(got, "thinking") || !strings.Contains(got, "writing · 300 tok") {
		t.Fatalf("%q", got)
	}
}

func TestHoldPromptBlocksSpinner(t *testing.T) {
	var buf safeBuffer
	restore := TestHook(&buf, true, 5*time.Millisecond, nil)
	defer restore()
	HoldPrompt(true)
	defer HoldPrompt(false)
	stop := Start("thinking")
	time.Sleep(20 * time.Millisecond)
	stop()
	ResetDisplay()
	if buf.Len() != 0 {
		t.Fatalf("drew while prompt held: %q", buf.String())
	}
}

func TestSpinnerCallSiteLabels(t *testing.T) {
	labels := []string{"understanding", "loading memory", "thinking", "planning", "working", "running", "exporting", "fetching"}
	for _, label := range labels {
		var buf safeBuffer
		restore := TestHook(&buf, true, 5*time.Millisecond, nil)
		stop := Start(label)
		time.Sleep(12 * time.Millisecond)
		stop()
		restore()
		if !strings.Contains(buf.String(), hideCursor) || !strings.Contains(buf.String(), label) {
			t.Fatalf("%s: %q", label, buf.String())
		}
	}
}

// A notice in the middle of a wait has a line of its own: the text of the
// spinner is erased before it, in the same write order.
func TestNoticeAboveTheSpinner(t *testing.T) {
	defer ForceTheme(Palette{})()
	const text = "the router model could not classify this message"
	var buf safeBuffer
	defer TestHook(&buf, true, 2*time.Millisecond, nil)()
	stop := Start("choosing a model")
	time.Sleep(20 * time.Millisecond)
	NewEventSink(EventSinkOptions{Out: &buf, Err: &buf}).Emit(event.Notice{Level: event.LevelWarn, Text: text})
	time.Sleep(20 * time.Millisecond)
	stop()
	before, after, ok := strings.Cut(buf.String(), text+"\n")
	if !ok || !strings.Contains(before, "choosing a model") || !strings.HasSuffix(before, clearLine) {
		t.Fatalf("%q", buf.String())
	}
	if !strings.Contains(after, "choosing a model") {
		t.Errorf("the spinner stopped: %q", after)
	}
}

// Without a spinner a notice is its text and nothing else.
func TestNoticeWithoutATerminal(t *testing.T) {
	defer ForceTheme(Palette{})()
	var buf safeBuffer
	defer TestHook(&buf, false, time.Millisecond, nil)()
	NewEventSink(EventSinkOptions{Out: &buf, Err: &buf}).Emit(event.Notice{Level: event.LevelWarn, Text: "x"})
	if buf.String() != "x\n" {
		t.Errorf("%q", buf.String())
	}
}
