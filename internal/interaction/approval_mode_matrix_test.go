package interaction

import (
	"context"
	"testing"
)

// allQuestionKinds is the complete interaction.Kind set. A new kind must be
// added here so the approval-mode matrix below fails until its answer policy is
// decided deliberately.
func allQuestionKinds() []Kind {
	return []Kind{
		PlanApproval, ConfirmAction, OutsidePlan, RemoteConfirm, MCPPrivate,
		SetConfirm, IndexConfirm, RunConfirm, UndoConfirm, SensitiveWrite, RunWrittenFile,
		HostCommand, KeepFiles, CheckRunning,
	}
}

// approvalModeNeverAutoKinds is the documented never-auto list of the page
// approval mode (F8 contract): these reach the page even under all_safe.
func approvalModeNeverAutoKinds() map[Kind]bool {
	return map[Kind]bool{
		RemoteConfirm:  true,
		MCPPrivate:     true,
		SensitiveWrite: true,
		RunWrittenFile: true,
		HostCommand:    true,
		KeepFiles:      true,
		CheckRunning:   true,
	}
}

// TestApprovalModePolicyEveryKindMatrix pins the F8 matrix for every question
// kind under both modes:
//
//   - ask: every question reaches the transport exactly once;
//   - all_safe: every ordinary kind auto-approves WITHOUT the transport, while
//     the never-auto kinds still reach the transport once.
func TestApprovalModePolicyEveryKindMatrix(t *testing.T) {
	kinds := allQuestionKinds()
	if len(kinds) != 14 {
		t.Fatalf("%d kinds listed, want the 14 interaction kinds", len(kinds))
	}
	neverAuto := approvalModeNeverAutoKinds()
	for _, kind := range kinds {
		for _, mode := range []struct {
			name string
			auto bool
		}{{"ask", false}, {"all_safe", true}} {
			t.Run(mode.name+"/"+kind.String(), func(t *testing.T) {
				tr := &scriptTransport{answer: Answer{Choice: ChoiceReject}}
				p := NewApprovalModePolicy(mode.auto, tr)
				ans, err := p.Ask(context.Background(), Question{Kind: kind, Choices: []Choice{ChoiceApprove, ChoiceReject}})
				if err != nil {
					t.Fatal(err)
				}
				if !mode.auto || neverAuto[kind] {
					// Not auto-answerable here: the transport must be asked
					// exactly once and its answer returned unchanged.
					if len(tr.asked) != 1 || tr.asked[0] != kind {
						t.Fatalf("%v in %s bypassed the transport: asked %v", kind, mode.name, tr.asked)
					}
					if ans.Choice != ChoiceReject {
						t.Fatalf("%v in %s: transport answer %v, want reject", kind, mode.name, ans.Choice)
					}
					return
				}
				if len(tr.asked) != 0 {
					t.Fatalf("%v in %s reached the transport instead of auto-approving", kind, mode.name)
				}
				if ans.Choice != ChoiceApprove {
					t.Fatalf("%v in %s: auto answer %v, want approve", kind, mode.name, ans.Choice)
				}
			})
		}
	}
}
