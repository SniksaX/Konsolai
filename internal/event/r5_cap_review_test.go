package event

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Adversarial cap review of the v0.8 live tool-output stream. The page caps one
// tool call at MaxToolOutputBytes; these tests try to bypass it with one huge
// delta, with a long sequence of deltas past the cap, with two concurrent tool
// calls, and with a multi-byte rune on the cap boundary. Production wiring
// (agent.toolLiveOutput) never calls the WithLimits test seam, so the default
// constructor is the contract.
func TestLiveToolOutputCapCannotBeBypassed(t *testing.T) {
	t.Run("one huge delta", func(t *testing.T) {
		coalescer := NewToolOutputCoalescer("tool-1", nil)
		frames := coalescer.Add(strings.Repeat("a", MaxToolOutputBytes*3))
		var content strings.Builder
		truncated := 0
		for _, frame := range frames {
			if frame.ID != "tool-1" {
				t.Fatalf("frame id %q", frame.ID)
			}
			if frame.Truncated {
				truncated++
				if frame.Delta != "" {
					t.Fatalf("truncated frame carries a delta (%d bytes)", len(frame.Delta))
				}
				continue
			}
			content.WriteString(frame.Delta)
		}
		if got := content.Len(); got != MaxToolOutputBytes {
			t.Fatalf("streamed %d bytes, want exactly the %d-byte cap", got, MaxToolOutputBytes)
		}
		if truncated != 1 {
			t.Fatalf("%d truncated frames, want exactly one", truncated)
		}
		if !coalescer.Capped() {
			t.Fatal("coalescer is not capped after the overflow")
		}
		// Everything after the cap is dropped: no content and no second marker.
		if extra := coalescer.Add("late delta"); len(extra) != 0 {
			t.Fatalf("post-cap Add emitted %v", extra)
		}
		if flush := coalescer.Flush(); len(flush) != 0 {
			t.Fatalf("post-cap Flush emitted %v", flush)
		}
	})

	t.Run("many deltas past the cap", func(t *testing.T) {
		coalescer := NewToolOutputCoalescer("tool-2", nil)
		chunk := strings.Repeat("b", 4096)
		var frames []ToolOutput
		for i := 0; i < 200; i++ { // 800 KiB offered, cap is 256 KiB
			frames = append(frames, coalescer.Add(chunk)...)
			frames = append(frames, coalescer.Add(chunk)...)
		}
		var content strings.Builder
		truncated := 0
		for _, frame := range frames {
			if frame.Truncated {
				truncated++
			} else {
				content.WriteString(frame.Delta)
			}
		}
		if content.Len() > MaxToolOutputBytes {
			t.Fatalf("streamed %d bytes past the %d-byte cap", content.Len(), MaxToolOutputBytes)
		}
		if truncated != 1 {
			t.Fatalf("%d truncated frames, want exactly one", truncated)
		}
	})

	t.Run("two tools have independent caps", func(t *testing.T) {
		one := NewToolOutputCoalescer("first", nil)
		two := NewToolOutputCoalescer("second", nil)
		oversize := strings.Repeat("c", MaxToolOutputBytes+1024)
		framesOne := one.Add(oversize)
		framesTwo := two.Add(oversize)
		if !one.Capped() || !two.Capped() {
			t.Fatal("one of the two coalescers was not capped")
		}
		for _, frames := range [][]ToolOutput{framesOne, framesTwo} {
			truncated := 0
			for _, frame := range frames {
				if frame.Truncated {
					truncated++
				}
			}
			if truncated != 1 {
				t.Fatalf("%d truncated frames for one tool, want one", truncated)
			}
		}
	})

	t.Run("multi-byte rune on the cap boundary", func(t *testing.T) {
		coalescer := NewToolOutputCoalescer("utf8", nil)
		// "é" is two bytes: starting one byte before the cap splits it.
		delta := strings.Repeat("a", MaxToolOutputBytes-1) + strings.Repeat("é", 8)
		frames := coalescer.Add(delta)
		var content strings.Builder
		truncated := 0
		for _, frame := range frames {
			if frame.Truncated {
				truncated++
				continue
			}
			content.WriteString(frame.Delta)
		}
		if !utf8.ValidString(content.String()) {
			t.Fatalf("streamed content is not valid UTF-8 at the cap boundary")
		}
		if content.Len() > MaxToolOutputBytes {
			t.Fatalf("streamed %d bytes past the cap", content.Len())
		}
		if truncated != 1 {
			t.Fatalf("%d truncated frames, want one", truncated)
		}
	})

	t.Run("empty delta and nil coalescer are safe", func(t *testing.T) {
		coalescer := NewToolOutputCoalescer("empty", nil)
		if frames := coalescer.Add(""); len(frames) != 0 {
			t.Fatalf("empty Add emitted %v", frames)
		}
		var nilCoalescer *ToolOutputCoalescer
		if frames := nilCoalescer.Add("x"); len(frames) != 0 {
			t.Fatalf("nil Add emitted %v", frames)
		}
		if nilCoalescer.Capped() || len(nilCoalescer.Flush()) != 0 {
			t.Fatal("nil coalescer is not inert")
		}
	})
}
