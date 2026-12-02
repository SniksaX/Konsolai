package tools

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
)

// liveDeltaSink collects the live output deltas of one run; the shell's stdout
// and stderr are copied by two goroutines, so it is mutex-guarded.
type liveDeltaSink struct {
	mu     sync.Mutex
	deltas []string
}

func (s *liveDeltaSink) emit(delta string) {
	s.mu.Lock()
	s.deltas = append(s.deltas, delta)
	s.mu.Unlock()
}

func (s *liveDeltaSink) frames() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.deltas...)
}

func (s *liveDeltaSink) joined() string {
	return strings.Join(s.frames(), "")
}

// runShellAgainst runs one run_shell action against the real shell and returns
// the result. When ctx carries a live-output callback the deltas reach it.
func runShellAgainst(t *testing.T, ctx context.Context, cmd string) Result {
	t.Helper()
	action, err := shellToolFor(t).Prepare(`{"cmd":` + quoteJSON(cmd) + `}`)
	if err != nil {
		t.Fatalf("prepare shell: %v", err)
	}
	res, err := action.Run(ctx)
	if err != nil {
		t.Fatalf("run shell: %v", err)
	}
	return res
}

// TestShellOutputStreamsInOrderAndIsCapped is the live shell contract: stdout
// and stderr deltas reach the callback as the command runs (per-stream order
// preserved), the captured Result.Output stays byte-identical to a run without
// a callback, and the emission layer stops at its cap, after which no more
// deltas arrive.
func TestShellOutputStreamsInOrderAndIsCapped(t *testing.T) {
	const cmd = "printf 'out-one\\n'; printf 'err-one\\n' >&2; printf 'out-two\\n'"

	// Without a callback: the historical capture.
	plain := runShellAgainst(t, context.Background(), cmd)
	if plain.IsError || plain.Meta != "exit 0" {
		t.Fatalf("plain shell result %+v", plain)
	}

	// With a live callback: the same captured bytes plus the deltas.
	sink := &liveDeltaSink{}
	live := runShellAgainst(t, WithOutput(context.Background(), sink.emit), cmd)
	if live.Output != plain.Output || live.Meta != plain.Meta || live.IsError != plain.IsError {
		t.Fatalf("live run changed the captured result\n live %+v\nplain %+v", live, plain)
	}
	streamed := sink.joined()
	for _, want := range []string{"out-one\n", "err-one\n", "out-two\n"} {
		if strings.Count(streamed, want) != 1 {
			t.Fatalf("streamed %q misses or repeats %q", streamed, want)
		}
	}
	if strings.Index(streamed, "out-one\n") > strings.Index(streamed, "out-two\n") {
		t.Fatalf("stdout order changed: %q", streamed)
	}

	// The emission layer caps the live stream: the first bytes are delivered, a
	// single truncated frame closes it, and the captured output keeps every byte.
	coalescer := event.NewToolOutputCoalescer("call-live", nil).WithLimits(time.Hour, 1<<20, 16)
	var mu sync.Mutex
	var frames []event.ToolOutput
	collect := func(delta string) {
		got := coalescer.Add(delta)
		mu.Lock()
		frames = append(frames, got...)
		mu.Unlock()
	}
	capped := runShellAgainst(t, WithOutput(context.Background(), collect), "printf 'abcdefghijklmnopqrstuvwxyz'")
	mu.Lock()
	frames = append(frames, coalescer.Flush()...)
	collected := append([]event.ToolOutput(nil), frames...)
	mu.Unlock()
	if !strings.Contains(capped.Output, "abcdefghijklmnopqrstuvwxyz") {
		t.Fatalf("captured output lost bytes after the live cap: %q", capped.Output)
	}
	var deltas strings.Builder
	truncated := 0
	for _, frame := range collected {
		if frame.Truncated {
			truncated++
			continue
		}
		deltas.WriteString(frame.Delta)
	}
	if got := deltas.String(); got != "abcdefghijklmnop" {
		t.Fatalf("live deltas %q, want exactly the first 16 bytes", got)
	}
	if truncated != 1 {
		t.Fatalf("%d truncated frames, want exactly 1", truncated)
	}
	if !coalescer.Capped() {
		t.Fatal("the coalescer never reported the cap")
	}
}

// TestWithOutputIgnoresNil pins the context seam: the callback only exists when
// it is non-nil, and a bare context carries none (so the historical paths are
// unchanged).
func TestWithOutputIgnoresNil(t *testing.T) {
	ctx := WithOutput(context.Background(), nil)
	if ctx == nil {
		t.Fatal("WithOutput(nil) returned a nil context")
	}
	if OutputFromContext(ctx) != nil {
		t.Fatal("a nil callback became visible in the context")
	}
	if OutputFromContext(context.Background()) != nil {
		t.Fatal("a bare context carries a callback")
	}
	called := 0
	ctx = WithOutput(context.Background(), func(string) { called++ })
	if OutputFromContext(ctx) == nil {
		t.Fatal("the callback is not visible in its context")
	}
	if called != 0 {
		t.Fatalf("the callback ran before any tool (%d)", called)
	}
}
