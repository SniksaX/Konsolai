package interaction

// WEB-25 Track T: independent verification of G2(b) at the consent seam. The
// private-MCP and remote-model consents must NEVER be auto-answered by any
// approval shape the shipped binaries use:
//   - terminal approve-all / --yes (NewPolicy with a true predicate),
//   - the page "Don't ask" mode (NewApprovalModePolicy true),
//   - the headless --yes interactor (NewNonInteractive true).
// An explicit terminal yes/no is delivered, and "approve the rest" memory from
// an earlier answer never covers a later consent question. Ordinary plan and
// per-action questions keep their approve-all auto-answer (the rule is specific
// to the consents).

import (
	"context"
	"testing"
)

// w25RecordingTransport records the questions a policy asked and answers from a
// queue (approve when the queue is empty).
type w25RecordingTransport struct {
	asked   []Question
	answers []Answer
}

func (r *w25RecordingTransport) Ask(_ context.Context, q Question) (Answer, error) {
	r.asked = append(r.asked, q)
	if len(r.answers) > 0 {
		answer := r.answers[0]
		r.answers = r.answers[1:]
		return answer, nil
	}
	return Answer{Choice: ChoiceApprove}, nil
}

func (r *w25RecordingTransport) askedKinds() map[Kind]int {
	out := make(map[Kind]int, len(r.asked))
	for _, question := range r.asked {
		out[question.Kind]++
	}
	return out
}

// w25Ask asks one question and returns the answer.
func w25Ask(t *testing.T, policy *Policy, question Question) Answer {
	t.Helper()
	answer, err := policy.Ask(context.Background(), question)
	if err != nil {
		t.Fatalf("%s: %v", question.Kind, err)
	}
	return answer
}

// TestW25ApprovalShapesNeverAutoAnswerTheConsents runs the three shipped
// auto-approval shapes against both consent questions and the ordinary control.
func TestW25ApprovalShapesNeverAutoAnswerTheConsents(t *testing.T) {
	cases := []struct {
		name  string
		build func(Transport) *Policy
	}{
		{name: "terminal approve-all", build: func(tr Transport) *Policy { return NewPolicy(func() bool { return true }, tr) }},
		{name: "page all_safe", build: func(tr Transport) *Policy { return NewApprovalModePolicy(true, tr) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr := &w25RecordingTransport{}
			policy := tc.build(tr)
			for _, question := range []Question{
				RemoteConfirmQuestion("api.example.test"),
				MCPPrivateQuestion("private-server"),
			} {
				answer := w25Ask(t, policy, question)
				if answer.Decision() != Approve {
					t.Fatalf("%s consent answer %v, want the transport's approve", question.Kind, answer.Decision())
				}
			}
			asked := tr.askedKinds()
			if asked[RemoteConfirm] != 1 || asked[MCPPrivate] != 1 {
				t.Fatalf("consents asked %v, want both exactly once", asked)
			}
			// The ordinary questions keep their auto-answer in both shapes.
			for _, question := range []Question{
				PlanApprovalQuestion("approve the plan", "step one"),
				OutsidePlanQuestion("outside call", "echo hi"),
			} {
				w25Ask(t, policy, question)
			}
			if len(tr.asked) != 2 {
				t.Fatalf("the ordinary questions reached the transport: asked %v", tr.askedKinds())
			}
		})
	}
}

// TestW25HeadlessNeverApprovesTheConsents pins the one-shot/headless shape: the
// --yes interactor refuses both consents and refuses everything without --yes.
func TestW25HeadlessNeverApprovesTheConsents(t *testing.T) {
	for _, yes := range []bool{false, true} {
		for _, question := range []Question{
			RemoteConfirmQuestion("api.example.test"),
			MCPPrivateQuestion("private-server"),
		} {
			answer, err := NewNonInteractive(yes).Ask(context.Background(), question)
			if err != nil {
				t.Fatalf("headless yes=%v %s: %v", yes, question.Kind, err)
			}
			if answer.Decision() == Approve {
				t.Fatalf("headless yes=%v auto-approved the %s consent", yes, question.Kind)
			}
		}
	}
	// The ordinary control still follows --yes.
	answer, err := NewNonInteractive(true).Ask(context.Background(), PlanApprovalQuestion("approve the plan", "step one"))
	if err != nil || answer.Decision() != Approve {
		t.Fatalf("headless --yes ordinary question %v err=%v", answer.Decision(), err)
	}
}

// TestW25ExplicitAnswerIsDeliveredAndMemoryDoesNotCoverLaterConsents drives the
// explicit yes/no path and the approve-all-memory rule: the answer reaches the
// core, and a later consent still asks even after an earlier "approve the rest".
func TestW25ExplicitAnswerIsDeliveredAndMemoryDoesNotCoverLaterConsents(t *testing.T) {
	for _, explicit := range []Answer{{Choice: ChoiceYes}, {Choice: ChoiceNo}} {
		tr := &w25RecordingTransport{answers: []Answer{explicit}}
		policy := NewPolicy(func() bool { return true }, tr)
		answer := w25Ask(t, policy, MCPPrivateQuestion("private-server"))
		if answer.Choice != explicit.Choice {
			t.Fatalf("explicit %v delivered as %v", explicit.Choice, answer.Choice)
		}
		if got := tr.askedKinds()[MCPPrivate]; got != 1 {
			t.Fatalf("the explicit answer was not asked through the transport: %v", tr.askedKinds())
		}
	}

	// An approve-all answer is remembered but never covers a never-auto consent.
	tr := &w25RecordingTransport{answers: []Answer{{Choice: ChoiceApproveAll}, {Choice: ChoiceApproveAll}}}
	policy := NewPolicy(func() bool { return true }, tr)
	if answer := w25Ask(t, policy, MCPPrivateQuestion("private-server")); answer.Choice != ChoiceApproveAll {
		t.Fatalf("first consent answer %v", answer.Choice)
	}
	if answer := w25Ask(t, policy, MCPPrivateQuestion("private-server")); answer.Choice != ChoiceApproveAll {
		t.Fatalf("second consent answer %v, want the transport's answer again", answer.Choice)
	}
	if got := tr.askedKinds()[MCPPrivate]; got != 2 {
		t.Fatalf("approve-all memory covered the later private-MCP consent: asked %v", tr.askedKinds())
	}
}
