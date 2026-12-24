package repl

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// syncSink is a writer that is safe on its own, so a race reported by this
// test can only come from nlWriter's own newline tracking.
type syncSink struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncSink) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// The welcome banner (io.WriteString from the banner goroutine) and the probe
// updater (fmt.Fprint from welcomeState.update) write the same nlWriter at the
// same time while the REPL may call ensureNL. The newline tracking must be safe
// under -race, and each writer's own output must stay whole and in order.
func TestNLWriterConcurrentWriters(t *testing.T) {
	const rounds = 200
	sink := &syncSink{}
	n := &nlWriter{w: sink}
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { // the banner goroutine path
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			_, _ = io.WriteString(n, fmt.Sprintf("B%03d|", i))
		}
	}()
	go func() { // the welcome probe update path
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			fmt.Fprint(n, fmt.Sprintf("P%03d|", i))
		}
	}()
	go func() { // the REPL before it prints a prompt
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			n.ensureNL()
		}
	}()
	wg.Wait()
	n.ensureNL()

	out := sink.String()
	for _, prefix := range []string{"B", "P"} {
		next := 0
		for _, chunk := range strings.Split(strings.ReplaceAll(out, "\n", ""), "|") {
			if !strings.HasPrefix(chunk, prefix) {
				continue
			}
			if want := fmt.Sprintf("%s%03d", prefix, next); chunk != want {
				t.Fatalf("writer %s: got chunk %q, want %q (output interleaved or reordered)", prefix, chunk, want)
			}
			next++
		}
		if next != rounds {
			t.Fatalf("writer %s: %d chunks reached the sink, want %d", prefix, next, rounds)
		}
	}
	if !strings.HasSuffix(out, "\n") {
		t.Fatalf("output must end with a newline after ensureNL, got %q", out[max(0, len(out)-10):])
	}
}

// Clearing what is below does not leave an unfinished line.
func TestNLWriterIgnoresClearing(t *testing.T) {
	sink := &syncSink{}
	n := &nlWriter{w: sink}
	for _, c := range []struct{ write, want string }{
		{"a\n" + theme.ClearBelow, ""}, {theme.ClearBelow, ""}, {"b" + theme.ClearBelow, "\n"},
	} {
		_, _ = io.WriteString(n, c.write)
		before := len(sink.String())
		if n.ensureNL(); sink.String()[before:] != c.want {
			t.Errorf("after %q: %q", c.write, sink.String()[before:])
		}
	}
}
