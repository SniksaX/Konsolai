package store

import (
	"context"
	"testing"
)

// The decision column refuses a word that it does not know, and then the
// command is missing from the history.
func TestActionOfAWrittenFileIsStored(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/tmp/written", Mode: "code", Title: "written"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"approved", "rejected", "code_running_approved"}
	for i, decision := range []string{"run_written_approved", "run_written_rejected", "code_running_approved"} {
		if err := s.RecordAction(ctx, ActionIn{SessionID: id, Seq: i + 1, Tool: "run_shell", Kind: "mutating", Decision: decision}); err != nil {
			t.Fatalf("%s: %v", decision, err)
		}
	}
	rows, err := s.ListActions(ctx, id)
	if err != nil || len(rows) != len(want) {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	for i, row := range rows {
		if row.Decision != want[i] {
			t.Errorf("row %d: %q, want %q", i, row.Decision, want[i])
		}
	}
}
