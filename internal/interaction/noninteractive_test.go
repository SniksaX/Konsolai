package interaction

import (
	"context"
	"testing"
)

func TestNonInteractive(t *testing.T) {
	questions := []Question{
		PlanApprovalQuestion("plan", "preview"),
		OutsidePlanQuestion("outside", "preview"),
		RemoteConfirmQuestion("example.test"),
		MCPPrivateQuestion("srv"),
		SetConfirmQuestion("set"),
		IndexConfirmQuestion("index"),
		RunConfirmQuestion("run", "cmd"),
		UndoConfirmQuestion("undo"),
	}
	none := NewNonInteractive(false)
	for _, q := range questions {
		ans, err := none.Ask(context.Background(), q)
		if err != nil || ans.Decision() != Reject {
			t.Fatalf("without --yes %v: %v %v", q.Kind, ans.Decision(), err)
		}
	}
	yes := NewNonInteractive(true)
	for _, q := range questions {
		ans, err := yes.Ask(context.Background(), q)
		if err != nil {
			t.Fatalf("with --yes %v: %v", q.Kind, err)
		}
		// G2 privacy: --yes never approves a consent that sends data off the
		// machine (the remote confirmation or the private MCP server), so a
		// headless frontend refuses those instead.
		want := Approve
		if q.Kind == RemoteConfirm || q.Kind == MCPPrivate {
			want = Reject
		}
		if ans.Decision() != want {
			t.Fatalf("with --yes %v: %v want %v", q.Kind, ans.Decision(), want)
		}
	}
}
