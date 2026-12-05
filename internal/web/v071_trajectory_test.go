package web

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// 0.7.1 A25/A8: a trajectory tool event is titled with the tool and its
// display target (the same target as the chat row), never the raw JSON
// arguments, and a recorded action carries a timing block.
func TestV071TrajectoryToolTitlesAndTiming(t *testing.T) {
	ws := t.TempDir()
	started := time.Date(2026, 12, 5, 14, 25, 37, 0, time.UTC)
	exit0 := 0
	acts := []store.ActionRow{
		{Seq: 3, Tool: "write_file", Args: []byte(`{"path":"` + filepath.Join(ws, "src", "db.ts") + `","content":"export const db = 1\n"}`), Kind: "mutating", Decision: "auto", StartedAt: &started, DurationMS: 12, Output: "wrote src/db.ts"},
		{Seq: 5, Tool: "run_shell", Args: []byte(`{"cmd":"echo ok"}`), Kind: "readonly", Decision: "auto", StartedAt: &started, DurationMS: 40, ExitCode: &exit0, Output: "ok"},
		{Seq: 7, Tool: "list_dir", Args: []byte(`{}`), Kind: "readonly", Decision: "auto", Output: "a\nb"},
	}
	events := buildTrajectoryAt(nil, acts, nil, ws)
	if len(events) != 3 {
		t.Fatalf("%d events", len(events))
	}
	want := []string{"write_file src/db.ts", "run_shell echo ok", "list_dir ."}
	for i, ev := range events {
		if ev.Summary != want[i] {
			t.Errorf("event %d summary %q, want %q", i, ev.Summary, want[i])
		}
	}
	write := events[0]
	if write.Timing == nil || write.Timing.StartedAt != "2026-12-05T14:25:37Z" || write.Timing.DurationMS != 12 {
		t.Fatalf("recorded tool event timing %+v", write.Timing)
	}
	if write.Tokens != nil {
		t.Fatalf("a tool event has no tokens, got %+v", write.Tokens)
	}
	if events[2].Timing != nil {
		t.Fatalf("an old row without a start time keeps timing null, got %+v", events[2].Timing)
	}
}
