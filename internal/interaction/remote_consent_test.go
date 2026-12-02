package interaction

import (
	"context"
	"testing"
)

// The G2 privacy rule: a consent that sends data off the machine (the
// remote-model confirmation and the private MCP server) is only approved by an
// explicit answer or the configured privacy setting, never by approve-all
// state. The shared policy therefore never auto-answers either question.

// TestPolicyAutoNeverAnswersRemoteConfirm proves an approve-all predicate does
// not answer the remote confirmation: the transport is asked exactly once and
// its explicit answer is returned.
func TestPolicyAutoNeverAnswersRemoteConfirm(t *testing.T) {
	for _, answer := range []Answer{
		{Choice: ChoiceNo},
		{Choice: ChoiceYes},
	} {
		tr := &scriptTransport{answer: answer}
		p := NewPolicy(func() bool { return true }, tr)
		ans, err := p.Ask(context.Background(), RemoteConfirmQuestion("example.test"))
		if err != nil {
			t.Fatal(err)
		}
		if len(tr.asked) != 1 || tr.asked[0] != RemoteConfirm {
			t.Fatalf("the remote confirmation bypassed the transport: asked %v", tr.asked)
		}
		if ans.Choice != answer.Choice {
			t.Fatalf("answer %v, want the transport's %v", ans.Choice, answer.Choice)
		}
	}
}

// TestPolicyAutoNeverAnswersMCPPrivate is the G2(b) rule: the same approve-all
// predicate that never answers RemoteConfirm also never answers the private-MCP
// consent. The transport is asked exactly once and its answer is returned.
func TestPolicyAutoNeverAnswersMCPPrivate(t *testing.T) {
	for _, answer := range []Answer{{Choice: ChoiceNo}, {Choice: ChoiceYes}} {
		tr := &scriptTransport{answer: answer}
		p := NewPolicy(func() bool { return true }, tr)
		ans, err := p.Ask(context.Background(), MCPPrivateQuestion("srv"))
		if err != nil {
			t.Fatal(err)
		}
		if len(tr.asked) != 1 || tr.asked[0] != MCPPrivate {
			t.Fatalf("the private-MCP consent bypassed the transport: asked %v", tr.asked)
		}
		if ans.Choice != answer.Choice {
			t.Fatalf("answer %v, want the transport's %v", ans.Choice, answer.Choice)
		}
	}
}

// TestNonInteractiveYesNeverApprovesRemoteConfirm proves headless --yes cannot
// approve the remote confirmation: without a user the headless policy refuses
// it (the entry's own explicit --yes path is the remote gate's choice, not the
// interactor's).
func TestNonInteractiveYesNeverApprovesRemoteConfirm(t *testing.T) {
	for _, yes := range []bool{false, true} {
		ans, err := NewNonInteractive(yes).Ask(context.Background(), RemoteConfirmQuestion("example.test"))
		if err != nil {
			t.Fatal(err)
		}
		if ans.Decision() != Reject {
			t.Fatalf("headless yes=%v remote answer %v, want reject", yes, ans.Decision())
		}
	}
}
