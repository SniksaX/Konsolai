package store

// WEB-33 (4): the stored action row must expose the decision, the reject reason
// and is_error, so the page can show blocked/denied instead of "exit not
// recorded"; and a timed-out shell run records the conventional timeout exit
// code (124) instead of the signal's -1/absent value.

import (
	"context"
	"testing"
	"time"
)

func newActionsTestSession(t *testing.T, s *Store) string {
	t.Helper()
	id, err := s.CreateSession(context.Background(), NewSession{
		Profile: "p", CWD: "/tmp/web33", Mode: "answer", Model: "m", Title: "actions",
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func recordAndLoadAction(t *testing.T, s *Store, in ActionIn) ActionRow {
	t.Helper()
	if err := s.RecordAction(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListActions(context.Background(), in.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Seq == in.Seq {
			return row
		}
	}
	t.Fatalf("action seq %d not found in %+v", in.Seq, rows)
	return ActionRow{}
}

func TestActionRowExposesDecisionAndError(t *testing.T) {
	s := openTest(t)
	id := newActionsTestSession(t, s)
	exitOne := 1
	row := recordAndLoadAction(t, s, ActionIn{
		SessionID: id, Seq: 1, Tool: "run_shell", Args: []byte(`{"cmd":"bun -e 'x'"}`),
		Kind: "mutating", Decision: "rejected", RejectReason: "user said no", IsError: true,
		Meta: "exit 1", Duration: 2 * time.Millisecond, Output: "error: user rejected",
	})
	if row.Decision != "rejected" || row.RejectReason != "user said no" || !row.IsError {
		t.Fatalf("row decision=%q reject_reason=%q is_error=%v", row.Decision, row.RejectReason, row.IsError)
	}
	if row.ExitCode != nil {
		t.Fatalf("a refused action recorded exit code %v", *row.ExitCode)
	}

	blocked := recordAndLoadAction(t, s, ActionIn{
		SessionID: id, Seq: 2, Tool: "run_shell", Args: []byte(`{"cmd":"bun -e 'x'"}`),
		Kind: "mutating", Decision: "gate_blocked", IsError: true,
		Output: "error: run_shell is locked until a plan is approved",
	})
	if blocked.Decision != "gate_blocked" || !blocked.IsError || blocked.RejectReason != "" {
		t.Fatalf("blocked row decision=%q reject_reason=%q is_error=%v", blocked.Decision, blocked.RejectReason, blocked.IsError)
	}

	// The newest-page query carries the same fields.
	page, _, err := s.ListActionsPage(context.Background(), id, 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range page {
		if row.Seq == 2 {
			found = true
			if row.Decision != "gate_blocked" || !row.IsError {
				t.Fatalf("page row decision=%q is_error=%v", row.Decision, row.IsError)
			}
		}
	}
	if !found {
		t.Fatalf("blocked action missing from the page: %+v", page)
	}
	_ = exitOne
}

func TestTimedOutActionRecordsTheTimeoutExitCode(t *testing.T) {
	s := openTest(t)
	id := newActionsTestSession(t, s)
	negative := -1
	row := recordAndLoadAction(t, s, ActionIn{
		SessionID: id, Seq: 1, Tool: "run_shell", Args: []byte(`{"cmd":"sleep 60"}`),
		Kind: "mutating", Decision: "auto", IsError: true, Meta: "timed out 60s",
		ExitCode: &negative, Output: "timed out after 60s",
	})
	if row.ExitCode == nil || *row.ExitCode != 124 {
		t.Fatalf("timeout exit code = %v, want the conventional 124", row.ExitCode)
	}
	if !row.IsError || row.Decision != "auto" {
		t.Fatalf("timeout row decision=%q is_error=%v", row.Decision, row.IsError)
	}
}

func TestApprovedShellActionWithoutExitCodeRecordsTheConvention(t *testing.T) {
	s := openTest(t)
	id := newActionsTestSession(t, s)
	row := recordAndLoadAction(t, s, ActionIn{
		SessionID: id, Seq: 1, Tool: "run_shell", Args: []byte(`{"cmd":"bun -e 'x'"}`),
		Kind: "mutating", Decision: "auto", IsError: true,
		Meta: `exec: "bun": executable file not found in $PATH`, Output: `exec: "bun": executable file not found in $PATH`,
	})
	if row.ExitCode == nil || *row.ExitCode != 127 {
		t.Fatalf("start-failure exit code = %v, want 127 (command not found)", row.ExitCode)
	}
}
