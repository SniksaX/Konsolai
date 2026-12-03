package store

// WEB-29b: actions.started_at is a real column now, and the WEB-29 meta marker
// is read-only legacy data. It must be parsed, stripped from the exposed Meta,
// and never leak further.

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestW29BActionStartedColumnAndLegacyMarker(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/tmp/w29b", Mode: "act", Title: "timing"})
	if err != nil {
		t.Fatal(err)
	}
	started := time.Date(2026, 12, 3, 12, 0, 0, 123456000, time.UTC)
	err = s.RecordAction(ctx, ActionIn{
		SessionID: id, Seq: 1, Tool: "read_file", Args: []byte(`{"path":"a"}`), Kind: "read",
		Decision: "auto", Duration: 25 * time.Millisecond, StartedAt: started,
		ToolCallID: "call-1", Output: "contents", Meta: "tool-meta",
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListActions(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("actions %d, want 1", len(rows))
	}
	row := rows[0]
	if row.StartedAt == nil || !row.StartedAt.Equal(started) {
		t.Fatalf("started_at %v, want the column value %v", row.StartedAt, started)
	}
	if row.DurationMS != 25 {
		t.Fatalf("duration_ms %d, want 25", row.DurationMS)
	}
	if row.ToolCallID != "call-1" {
		t.Fatalf("tool_call_id %q, want call-1", row.ToolCallID)
	}
	if row.Meta != "tool-meta" {
		t.Fatalf("meta %q, want tool-meta", row.Meta)
	}

	// A row written during WEB-29 carries the marker in meta and no column yet.
	legacyStarted := time.Date(2026, 12, 2, 9, 30, 0, 42, time.UTC)
	marker := "\n__konsolai_started_at=" + legacyStarted.Format(time.RFC3339Nano)
	if _, err := s.pool.Exec(ctx, `UPDATE actions SET started_at = NULL, meta = $1 WHERE session_id = $2::uuid AND seq = 1`, "legacy-meta"+marker, id); err != nil {
		t.Fatalf("seed legacy marker: %v", err)
	}
	rows, err = s.ListActions(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("legacy actions %d, want 1", len(rows))
	}
	legacy := rows[0]
	if legacy.StartedAt == nil || !legacy.StartedAt.Equal(legacyStarted) {
		t.Fatalf("legacy started_at %v, want %v", legacy.StartedAt, legacyStarted)
	}
	if strings.Contains(legacy.Meta, "__konsolai_started_at") || strings.Contains(legacy.Meta, legacyStarted.Format(time.RFC3339Nano)) {
		t.Fatalf("legacy marker leaked into Meta: %q", legacy.Meta)
	}
	if legacy.Meta != "legacy-meta" {
		t.Fatalf("legacy Meta %q, want legacy-meta without the marker", legacy.Meta)
	}
	page, _, err := s.ListActionsPage(ctx, id, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 1 || page[0].StartedAt == nil || !page[0].StartedAt.Equal(legacyStarted) || strings.Contains(page[0].Meta, "__konsolai_started_at") {
		t.Fatalf("legacy page row %+v", page)
	}
}
