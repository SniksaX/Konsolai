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
		// C1 privacy: --yes never approves the remote confirmation, so a
		// headless frontend refuses it instead.
		want := Approve
		if q.Kind == RemoteConfirm {
			want = Reject
		}
		if ans.Decision() != want {
			t.Fatalf("with --yes %v: %v want %v", q.Kind, ans.Decision(), want)
		}
	}
}
