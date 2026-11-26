package tools

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestLineLimiterUnderLimit(t *testing.T) {
	var buf bytes.Buffer
	l := NewLineLimiter(&buf)
	if _, err := l.Write([]byte("a\nb\nc\n")); err != nil {
		t.Fatal(err)
	}
	l.Flush()
	if got := buf.String(); got != "a\nb\nc\n" {
		t.Fatalf("got %q", got)
	}
}

func TestLineLimiterExactLimit(t *testing.T) {
	var buf bytes.Buffer
	l := NewLineLimiter(&buf)
	var in strings.Builder
	for i := range lineLimit {
		fmt.Fprintf(&in, "L%d\n", i)
	}
	if _, err := l.Write([]byte(in.String())); err != nil {
		t.Fatal(err)
	}
	l.Flush()
	if got := buf.String(); got != in.String() {
		t.Fatalf("passthrough mismatch len=%d want=%d", len(got), len(in.String()))
	}
	if l.Hidden() != 0 {
		t.Fatalf("unexpected hidden count %d", l.Hidden())
	}
}

func TestLineLimiterOverflowCount(t *testing.T) {
	const extra = 7
	var buf bytes.Buffer
	l := NewLineLimiter(&buf)
	var in strings.Builder
	for i := range lineLimit + extra {
		fmt.Fprintf(&in, "L%d\n", i)
	}
	if _, err := l.Write([]byte(in.String())); err != nil {
		t.Fatal(err)
	}
	l.Flush()
	wantShown := 0
	for i := range lineLimit {
		wantShown += len(fmt.Sprintf("L%d\n", i))
	}
	if buf.Len() != wantShown {
		t.Fatalf("shown %d bytes, want %d", buf.Len(), wantShown)
	}
	if l.Hidden() != extra {
		t.Fatalf("hidden %d want %d", l.Hidden(), extra)
	}
	if l.Shown() != lineLimit {
		t.Fatalf("shown %d want %d", l.Shown(), lineLimit)
	}
}

func TestLineLimiterPartialChunks(t *testing.T) {
	var buf bytes.Buffer
	l := NewLineLimiter(&buf)
	for _, chunk := range []string{"hel", "lo\nwor", "ld\n"} {
		if _, err := l.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	l.Flush()
	if got := buf.String(); got != "hello\nworld\n" {
		t.Fatalf("got %q", got)
	}
}
