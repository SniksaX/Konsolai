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
	for _, kind := range []Kind{PlanApproval, ConfirmAction, OutsidePlan, SetConfirm, IndexConfirm, RunConfirm, UndoConfirm} {
		tr := &scriptTransport{answer: Answer{Choice: ChoiceReject}}
		p := NewApprovalModePolicy(true, tr)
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
		p := NewApprovalModePolicy(true, tr)
		ans, err := p.Ask(context.Background(), Question{Kind: kind})
		if err != nil || ans.Choice != ChoiceReject {
			t.Fatalf("%v: never-auto answer %v err=%v", kind, ans.Choice, err)
		}
		if len(tr.asked) != 1 || tr.asked[0] != kind {
			t.Fatalf("%v bypassed the transport", kind)
		}
	}
}

// TestLegacyPolicyAutoNeverAnswersAnyConsent is the G2(b) rule at the shared
// terminal/headless approve-all (/yes) seam: the private-MCP consent is never
// auto-answered, exactly like the remote-model confirmation. The transport is
// asked and its explicit answer is returned.
func TestLegacyPolicyAutoNeverAnswersAnyConsent(t *testing.T) {
	for _, question := range []Question{
		MCPPrivateQuestion("srv"),
		RemoteConfirmQuestion("example.test"),
	} {
		tr := &scriptTransport{answer: Answer{Choice: ChoiceNo}}
		p := NewPolicy(func() bool { return true }, tr)
		ans, err := p.Ask(context.Background(), question)
		if err != nil || ans.Choice != ChoiceNo {
			t.Fatalf("%s auto answer %v err=%v", question.Kind, ans.Choice, err)
		}
		if len(tr.asked) != 1 || tr.asked[0] != question.Kind {
			t.Fatalf("%s bypassed the transport: %v", question.Kind, tr.asked)
		}
	}
}
