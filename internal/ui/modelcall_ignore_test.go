package ui

import (
	"bytes"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
)

// TestEventSinkIgnoresModelCall keeps the frozen terminal contract: the F9
// model_call kind is live data for the page, and the terminal renderer prints
// no bytes for it, so the recorded terminal output is unchanged.
func TestEventSinkIgnoresModelCall(t *testing.T) {
	out, errOut := &bytes.Buffer{}, &bytes.Buffer{}
	sink := NewEventSink(EventSinkOptions{Out: out, Err: errOut})
	first := int64(0)
	sink.Emit(event.TurnStarted{})
	sink.Emit(event.ModelCall{
		Model:        "test-model",
		StartedAt:    "2026-12-02T12:00:00Z",
		DurationMS:   1200,
		FirstTokenMS: &first,
		Reasoning:    "the provider returned reasoning",
		ToolCalls:    []event.ToolCallBlock{{ID: "c1", Name: "write_file", Arguments: "{}"}},
	})
	sink.Emit(event.TurnEnded{Status: event.StatusFinished})
	if out.Len() != 0 || errOut.Len() != 0 {
		t.Fatalf("terminal sink wrote %q / %q for model_call", out.String(), errOut.String())
	}
}
