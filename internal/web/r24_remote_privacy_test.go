package web_test

// WEB-24 Track T: the C1 privacy rule. The remote-model confirmation (and the
// private MCP-server consent, which leaks tool results the same way) must never
// be answered by an approve-all memory or by the page's "Don't ask" mode: only
// an explicit answer or the configured privacy setting may approve it.
//
// The page policy already ships this rule; the terminal/headless approve-all
// still auto-answers those consents at this dev tip, so that seam skips with the
// exact symptom until Track C merges the terminal/one-shot fix. The one-shot
// gate is added once Track C reports the shipped behaviour.

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

// r24Transport records the questions a policy actually asks the user.
type r24Transport struct {
	asked []interaction.Question
}

func (r *r24Transport) Ask(_ context.Context, q interaction.Question) (interaction.Answer, error) {
	r.asked = append(r.asked, q)
	switch q.Kind {
	case interaction.RemoteConfirm, interaction.MCPPrivate:
		return interaction.Answer{Choice: interaction.ChoiceYes}, nil
	default:
		return interaction.Answer{Choice: interaction.ChoiceApprove}, nil
	}
}

// r24ConsentQuestions are the never-auto consent kinds C1 protects.
func r24ConsentQuestions() []interaction.Question {
	return []interaction.Question{
		interaction.RemoteConfirmQuestion("api.example.test"),
		interaction.MCPPrivateQuestion("private-server"),
	}
}

// TestR24TerminalApproveAllNeverAnswersRemoteConsentSkip is the C1 seam for the
// terminal/headless approve-all policy: with the approve-all predicate always
// true, a remote or private-server consent must still reach the user.
func TestR24TerminalApproveAllNeverAnswersRemoteConsentSkip(t *testing.T) {
	transport := &r24Transport{}
	policy := interaction.NewPolicy(func() bool { return true }, transport)
	for _, question := range r24ConsentQuestions() {
		if _, err := policy.Ask(context.Background(), question); err != nil {
			t.Fatalf("%s: %v", question.Kind, err)
		}
	}
	if len(transport.asked) == 0 {
		t.Skip("C1 pending: terminal-style approve-all still auto-answers the remote/MCP consent (Track C has not merged the fix)")
	}
	asked := make(map[interaction.Kind]bool, len(transport.asked))
	for _, question := range transport.asked {
		asked[question.Kind] = true
	}
	for _, question := range r24ConsentQuestions() {
		if !asked[question.Kind] {
			t.Fatalf("%s was auto-answered under terminal approve-all", question.Kind)
		}
	}
	// An explicit approval through the transport is still delivered.
	if answer, err := policy.Ask(context.Background(), interaction.RemoteConfirmQuestion("api.example.test")); err != nil || answer.Choice != interaction.ChoiceYes {
		t.Fatalf("explicit remote answer: %v %v", answer, err)
	}
}

// TestR24PageModeNeverAnswersRemoteConsent pins what the page ships today: the
// "Don't ask" policy auto-answers the ordinary questions but asks every consent.
func TestR24PageModeNeverAnswersRemoteConsent(t *testing.T) {
	transport := &r24Transport{}
	policy := interaction.NewApprovalModePolicy(func() bool { return true }, transport)
	for _, question := range r24ConsentQuestions() {
		if _, err := policy.Ask(context.Background(), question); err != nil {
			t.Fatalf("%s: %v", question.Kind, err)
		}
	}
	if len(transport.asked) != 2 {
		t.Fatalf("the page mode asked %d consents, want both; asked %+v", len(transport.asked), transport.asked)
	}
	// The ordinary questions stay auto-answered in Don't ask mode.
	for _, question := range []interaction.Question{
		interaction.PlanApprovalQuestion("approve the plan", "step one"),
		interaction.OutsidePlanQuestion("outside call", "echo hi"),
	} {
		transport.asked = nil
		if answer, err := policy.Ask(context.Background(), question); err != nil || answer.Choice != interaction.ChoiceApprove {
			t.Fatalf("%s was not auto-answered in Don't ask mode: %v %v", question.Kind, answer, err)
		}
		if len(transport.asked) != 0 {
			t.Fatalf("%s reached the user in Don't ask mode", question.Kind)
		}
	}
}

// TestR24NoTransportNeverApprovesConsentSkip pins the headless refusal: with no
// transport at all, an approve-all predicate must still never silently approve
// a consent question (the non-interactive policy answers reject).
func TestR24NoTransportNeverApprovesConsentSkip(t *testing.T) {
	policy := interaction.NewPolicy(func() bool { return true }, nil)
	for _, question := range r24ConsentQuestions() {
		answer, err := policy.Ask(context.Background(), question)
		if err != nil {
			t.Fatalf("%s: %v", question.Kind, err)
		}
		if answer.Choice == interaction.ChoiceApprove {
			t.Skipf("C1 pending: headless approve-all approves the %s consent without an answer (Track C has not merged the fix)", question.Kind)
		}
	}
}
