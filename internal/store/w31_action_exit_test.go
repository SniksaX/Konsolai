package store

// WEB-31: the recorded shell exit code survives in the existing meta column
// (marker for new rows, historical "exit N" text for old rows) and is parsed
// into ActionRow.ExitCode.

import (
	"context"
	"testing"
)

func TestW31ActionExitCodeMarkerAndLegacyText(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/tmp/w31", Mode: "code", Title: "exit"})
	if err != nil {
		t.Fatal(err)
	}
	code := 1
	if err := s.RecordAction(ctx, ActionIn{
		SessionID: id, Seq: 1, Tool: "run_shell", Args: []byte(`{"cmd":"bun test"}`), Kind: "command",
		Decision: "auto", Output: "exit_code: 1\nfail",
		Meta: ActionMetaWithExitCode("exit 1", &code),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE actions SET meta = 'exit 2' WHERE session_id = $1::uuid AND seq = 2`, id); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordAction(ctx, ActionIn{
		SessionID: id, Seq: 2, Tool: "run_shell", Args: []byte(`{"cmd":"go test ./..."}`), Kind: "command",
		Decision: "auto", Meta: "exit 2", Output: "exit_code: 2\nfail",
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListActions(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows %d", len(rows))
	}
	for _, row := range rows {
		if row.ExitCode == nil {
			t.Fatalf("action %d has no parsed exit code (meta %q)", row.Seq, row.Meta)
		}
		if row.Seq == 1 && *row.ExitCode != 1 {
			t.Fatalf("marker exit code %d, want 1", *row.ExitCode)
		}
		if row.Seq == 2 && *row.ExitCode != 2 {
			t.Fatalf("legacy exit code %d, want 2", *row.ExitCode)
		}
	}
	page, _, err := s.ListActionsPage(ctx, id, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 2 || page[0].ExitCode == nil || page[1].ExitCode == nil {
		t.Fatalf("page rows lost the exit code: %+v", page)
	}
}
