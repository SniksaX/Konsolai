package web

import (
	"testing"

	"github.com/SniksaX/Konsolai/internal/store"
)

// TestRefusedRowsCarryTheirReason: every blocked or rejected stored row
// (guard rule, repeated command, approval refused, cwd rule) has a reason on
// the chat row and a decision line in the Trajectory.
func TestRefusedRowsCarryTheirReason(t *testing.T) {
	cases := []struct {
		name               string
		row                store.ActionRow
		blocked, denied    bool
		reason, trajectory string
	}{
		{"guard rule", store.ActionRow{Tool: "run_shell", Decision: "invalid", Output: "error: denied by rule escape: /tmp/x"},
			true, false, "denied by rule escape: /tmp/x", "denied: denied by rule escape: /tmp/x"},
		{"cwd rule", store.ActionRow{Tool: "run_shell", Decision: "invalid", Output: "error: cwd outside the project: ../x"},
			true, false, "cwd outside the project: ../x", "denied: cwd outside the project: ../x"},
		{"repeated command", store.ActionRow{Tool: "run_shell", Decision: "invalid",
			Output: "error: this command already succeeded at step 4 with exit 0; if the task is done, call finish"},
			true, false, "this command already succeeded at step 4 with exit 0; if the task is done, call finish",
			"denied: this command already succeeded at step 4 with exit 0; if the task is done, call finish"},
		{"approval refused, no reason typed", store.ActionRow{Tool: "write_file", Decision: "rejected", Output: "user rejected: "},
			false, true, "approval refused", "denied: approval refused"},
		{"approval refused with a reason", store.ActionRow{Tool: "write_file", Decision: "rejected", RejectReason: "not that file", Output: "user rejected: not that file"},
			false, true, "not that file", "denied: not that file"},
		{"run of a written file refused", store.ActionRow{Tool: "run_shell", Decision: "run_written_rejected", Output: "user rejected running a.sh written earlier in this turn"},
			false, true, "user rejected running a.sh written earlier in this turn", "denied: user rejected running a.sh written earlier in this turn"},
		{"argument error", store.ActionRow{Tool: "run_shell", Decision: "invalid", Output: "error: invalid arguments for run_shell; check the tool schema"},
			false, false, "invalid arguments for run_shell; check the tool schema", ""},
	}
	for _, tc := range cases {
		blocked, denied, _, _, reason := actionOutcome(tc.row)
		if blocked != tc.blocked || denied != tc.denied || reason != tc.reason {
			t.Errorf("%s: blocked %v denied %v reason %q", tc.name, blocked, denied, reason)
		}
		if got := refusedDecision(tc.row); got != tc.trajectory {
			t.Errorf("%s: trajectory decision %q, want %q", tc.name, got, tc.trajectory)
		}
	}
	if got := refusalOutcome("", "approval refused: not now"); got != "denied" {
		t.Fatalf("live approval refusal outcome %q", got)
	}
}
