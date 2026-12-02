package interaction

import (
	"context"
	"testing"
)

// TestApprovalModePolicyNeverAutoAnswersConsent pins the R3 rule: a page
// approval mode ("all_safe") may auto-answer ordinary plan and per-action
// questions, but it never covers a consent question that sends data off the
// machine (the remote-model confirmation and the private MCP server), and it
// never covers the code-running writes. Same predicate as the terminal /yes
// approve-all, different policy: /yes keeps its historical coverage.
func TestApprovalModePolicyNeverAutoAnswersConsent(t *testing.T) {
	auth := func() bool { return true }
	for _, kind := range []Kind{PlanApproval, ConfirmAction, OutsidePlan, SetConfirm, IndexConfirm, RunConfirm, UndoConfirm} {
		tr := &scriptTransport{answer: Answer{Choice: ChoiceReject}}
		p := NewApprovalModePolicy(auth, tr)
		ans, err := p.Ask(context.Background(), Question{Kind: kind})
		if err != nil || ans.Choice != ChoiceApprove {
			t.Fatalf("%v: auto answer %v err=%v", kind, ans.Choice, err)
		}
		if len(tr.asked) != 0 {
			t.Fatalf("%v: auto-approved question reached the transport", kind)
		}
	}
	for _, kind := range []Kind{RemoteConfirm, MCPPrivate, SensitiveWrite, RunWrittenFile} {
		tr := &scriptTransport{answer: Answer{Choice: ChoiceReject}}
		p := NewApprovalModePolicy(auth, tr)
		ans, err := p.Ask(context.Background(), Question{Kind: kind})
		if err != nil || ans.Choice != ChoiceReject {
			t.Fatalf("%v: never-auto answer %v err=%v", kind, ans.Choice, err)
		}
		if len(tr.asked) != 1 || tr.asked[0] != kind {
			t.Fatalf("%v bypassed the transport", kind)
		}
	}
}

// TestLegacyPolicyAutoStillCoversConsent keeps the terminal and headless
// approve-all (/yes) behaviour frozen: only the approval-mode policy excludes
// the consent questions.
func TestLegacyPolicyAutoStillCoversConsent(t *testing.T) {
	tr := &scriptTransport{answer: Answer{Choice: ChoiceReject}}
	p := NewPolicy(func() bool { return true }, tr)
	for _, kind := range []Kind{RemoteConfirm, MCPPrivate} {
		ans, err := p.Ask(context.Background(), Question{Kind: kind})
		if err != nil || ans.Choice != ChoiceApprove {
			t.Fatalf("%v: legacy auto answer %v err=%v", kind, ans.Choice, err)
		}
	}
	if len(tr.asked) != 0 {
		t.Fatalf("legacy auto asked %v", tr.asked)
	}
}
