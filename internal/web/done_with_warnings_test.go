package web

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/session"
)

type reasonRecorder struct {
	session.Service
	got map[string]string
}

func (r *reasonRecorder) SetSessionLastReason(_ context.Context, id, reason string) error {
	r.got[id] = reason
	return nil
}

// TestDoneWithWarningsStatusAndReason: exit 7 is the "done_with_warnings"
// status, and its reason is kept on the session (stored as finished) so a
// reload still shows the warning; a clean finish clears it.
func TestDoneWithWarningsStatusAndReason(t *testing.T) {
	if got := statusFor(7); got != event.StatusDoneWithWarnings {
		t.Fatalf("statusFor(7) = %q", got)
	}
	rec := &reasonRecorder{got: map[string]string{}}
	s := &Server{opts: Options{Sessions: rec}}
	reason := "stopped after steps with no new result · last check passed: pytest -q (exit 0)"
	s.persistTurnReason(context.Background(), "s1", event.StatusDoneWithWarnings, reason)
	if rec.got["s1"] != reason {
		t.Fatalf("stored %q", rec.got["s1"])
	}
	s.persistTurnReason(context.Background(), "s1", event.StatusFinished, "")
	if rec.got["s1"] != "" {
		t.Fatalf("a clean finish kept %q", rec.got["s1"])
	}
}
