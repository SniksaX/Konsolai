package interaction

import (
	"context"
	"testing"
)

// G2(b): the private-MCP-server consent sends a server's results off the
// machine, so it is never auto-answered by approve-all state (/yes, all_safe,
// --yes). It behaves exactly like the remote-model confirmation: an explicit
// answer decides, a non-interactive frontend refuses.
func TestMCPPrivateConsentIsNeverAutoAnswered(t *testing.T) {
	question := MCPPrivateQuestion("srv")
	if question.Kind != MCPPrivate {
		t.Fatalf("kind %v", question.Kind)
	}
	if !question.NeverAutoAnswered() {
		t.Fatal("the private-MCP question is auto-answerable")
	}
	if !RemoteConfirmQuestion("host").NeverAutoAnswered() {
		t.Fatal("the remote question lost its never-auto rule")
	}
	if PlanApprovalQuestion("plan", "").NeverAutoAnswered() {
		t.Fatal("an ordinary plan question is never-auto")
	}

	// The shared terminal/headless policy asks instead of auto-approving.
	for _, answer := range []Answer{{Choice: ChoiceYes}, {Choice: ChoiceNo}} {
		tr := &scriptTransport{answer: answer}
		policy := NewPolicy(func() bool { return true }, tr)
		ans, err := policy.Ask(context.Background(), question)
		if err != nil {
			t.Fatal(err)
		}
		if len(tr.asked) != 1 || tr.asked[0] != MCPPrivate {
			t.Fatalf("the private-MCP question bypassed the transport: asked %v", tr.asked)
		}
		if ans.Choice != answer.Choice {
			t.Fatalf("answer %v, want the transport's %v", ans.Choice, answer.Choice)
		}
	}

	// A headless frontend refuses it, with and without --yes.
	for _, yes := range []bool{false, true} {
		ans, err := NewNonInteractive(yes).Ask(context.Background(), question)
		if err != nil {
			t.Fatal(err)
		}
		if ans.Decision() != Reject {
			t.Fatalf("headless yes=%v private-MCP answer %v, want refuse", yes, ans.Decision())
		}
	}

	// The page approval-mode policy already shipped this rule; it must not
	// regress now that the shared predicate agrees.
	mode := NewApprovalModePolicy(func() bool { return true }, &scriptTransport{answer: Answer{Choice: ChoiceNo}})
	if _, err := mode.Ask(context.Background(), question); err != nil {
		t.Fatal(err)
	}
}
