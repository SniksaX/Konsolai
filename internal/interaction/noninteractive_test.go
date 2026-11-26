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
		if err != nil || ans.Decision() != Approve {
			t.Fatalf("with --yes %v: %v %v", q.Kind, ans.Decision(), err)
		}
	}
}
