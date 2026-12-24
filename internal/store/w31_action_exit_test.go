package store

// WEB-31: the actions.exit_code column wins, the WEB-31 marker and the
// historical "exit N" meta text remain fallbacks for old rows, and the marker
// is stripped from Meta.

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
)

func TestW31ActionExitCodeColumnAndLegacyFallbacks(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/tmp/w31", Mode: "code", Title: "exit"})
	if err != nil {
		t.Fatal(err)
	}
	columnCode, markerCode := 7, 1
	rowsIn := []ActionIn{
		{SessionID: id, Seq: 1, Tool: "run_shell", Args: []byte(`{"cmd":"bun test"}`), Kind: "command",
			Decision: "auto", Meta: "column", ExitCode: &columnCode, Output: "exit_code: 7\nfail"},
		{SessionID: id, Seq: 2, Tool: "run_shell", Args: []byte(`{"cmd":"go test ./..."}`), Kind: "command",
			Decision: "auto", Meta: "tool-meta\n__konsolai_exit_code=" + strconv.Itoa(markerCode), Output: "exit_code: 1\nfail"},
		{SessionID: id, Seq: 3, Tool: "run_shell", Args: []byte(`{"cmd":"go vet ./..."}`), Kind: "command",
			Decision: "auto", Meta: "exit 2", Output: "exit_code: 2\nfail"},
	}
	// The marker/legacy rows do not write the column (the writer is gone).
	for _, in := range rowsIn {
		if err := s.RecordAction(ctx, in); err != nil {
			t.Fatalf("record action %d: %v", in.Seq, err)
		}
	}
	rows, err := s.ListActions(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows %d", len(rows))
	}
	if rows[0].ExitCode == nil || *rows[0].ExitCode != 7 {
		t.Fatalf("column exit code %v, want 7", rows[0].ExitCode)
	}
	if rows[1].ExitCode == nil || *rows[1].ExitCode != 1 {
		t.Fatalf("marker exit code %v, want 1", rows[1].ExitCode)
	}
	if rows[1].Meta != "tool-meta" {
		t.Fatalf("marker not stripped from meta: %q", rows[1].Meta)
	}
	if rows[2].ExitCode == nil || *rows[2].ExitCode != 2 {
		t.Fatalf("legacy exit code %v, want 2", rows[2].ExitCode)
	}
	page, _, err := s.ListActionsPage(ctx, id, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 3 || page[0].ExitCode == nil || page[2].ExitCode == nil {
		t.Fatalf("page rows lost the exit code: %+v", page)
	}
	if _, err := s.pool.Exec(ctx, `ALTER TABLE actions DROP COLUMN exit_code`); err != nil {
		t.Fatal(err)
	}
	if err := s.VerifySchema(ctx); err == nil {
		t.Fatal("VerifySchema accepted a missing actions.exit_code")
	}
}

func TestW31SessionLastReasonPersistsAndClears(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/tmp/w31", Mode: "code", Title: "reason"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionLastReason(ctx, id, "stopped after rejected actions"); err != nil {
		t.Fatal(err)
	}
	sess, err := s.SessionByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if sess.LastReason != "stopped after rejected actions" {
		t.Fatalf("last_reason %q", sess.LastReason)
	}
	rows, err := s.NumberedSessions(ctx, "p", nil, "/tmp/w31", 10, false)
	if err != nil || len(rows) != 1 || rows[0].LastReason == "" {
		t.Fatalf("list last_reason %+v err %v", rows, err)
	}
	key := "ghp_" + strings.Repeat("z9Q8", 9)
	if err := s.SetSessionLastReason(ctx, id, "last check passed: MYVAR="+key+" sh t.sh"); err != nil {
		t.Fatal(err)
	}
	if sess, err = s.SessionByID(ctx, id); err != nil || strings.Contains(sess.LastReason, key) || !strings.Contains(sess.LastReason, "sh t.sh") {
		t.Fatalf("last_reason %q, %v", sess.LastReason, err)
	}
	if err := s.SetSessionLastReason(ctx, id, ""); err != nil {
		t.Fatal(err)
	}
	sess, err = s.SessionByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if sess.LastReason != "" {
		t.Fatalf("last_reason not cleared: %q", sess.LastReason)
	}
}

func TestW31VerifySchemaNamesTheNewColumns(t *testing.T) {
	for _, drop := range []struct {
		sql    string
		table  string
		column string
	}{
		{"ALTER TABLE actions DROP COLUMN exit_code", "actions", "exit_code"},
		{"ALTER TABLE sessions DROP COLUMN last_reason", "sessions", "last_reason"},
	} {
		s := openTest(t)
		ctx := context.Background()
		if _, err := s.pool.Exec(ctx, drop.sql); err != nil {
			t.Fatal(err)
		}
		err := s.VerifySchema(ctx)
		var schemaErr *SchemaError
		if !errors.As(err, &schemaErr) {
			t.Fatalf("drop %s: error %v, want *SchemaError", drop.column, err)
		}
		if schemaErr.Table != drop.table || schemaErr.Column != drop.column || schemaErr.Fix != "0017_action_exit_and_turn_reason.sql" {
			t.Fatalf("drop %s: SchemaError %+v", drop.column, schemaErr)
		}
	}
}
