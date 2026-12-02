package interaction

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
)

// G1: the page approval-mode policy stays mutable for the life of a turn. These
// tests pin the policy rule only (the web layer owns when it switches): the
// next question after SetMode follows the new mode, never-auto kinds always
// reach the transport in either mode, and a concurrent switch cannot race a
// question decision.

// TestApprovalModePolicyTogglesMidFlight walks one policy Ask -> all_safe -> Ask
// and proves the next question follows each switch without recreating it.
func TestApprovalModePolicyTogglesMidFlight(t *testing.T) {
	tr := &scriptTransport{answer: Answer{Choice: ChoiceReject}}
	p := NewApprovalModePolicy(false, tr)
	ctx := context.Background()

	// Ask: the ordinary question reaches the transport.
	if ans, err := p.Ask(ctx, PlanApprovalQuestion("plan", "preview")); err != nil || ans.Choice != ChoiceReject {
		t.Fatalf("ask mode answer %v err=%v", ans.Choice, err)
	}
	if len(tr.asked) != 1 || tr.asked[0] != PlanApproval {
		t.Fatalf("ask mode transport %v", tr.asked)
	}
	if p.Mode() || p.AutoApprove() {
		t.Fatalf("ask mode reported mode=%v auto=%v", p.Mode(), p.AutoApprove())
	}

	// all_safe: the same policy auto-answers the ordinary question from now on.
	p.SetMode(true)
	if !p.Mode() || !p.AutoApprove() {
		t.Fatalf("all_safe mode reported mode=%v auto=%v", p.Mode(), p.AutoApprove())
	}
	if ans, err := p.Ask(ctx, OutsidePlanQuestion("outside", "preview")); err != nil || ans.Choice != ChoiceApprove {
		t.Fatalf("all_safe answer %v err=%v", ans.Choice, err)
	}
	if len(tr.asked) != 1 {
		t.Fatalf("all_safe reached the transport: %v", tr.asked)
	}

	// Back to ask: the next question asks again on the very same policy.
	p.SetMode(false)
	if ans, err := p.Ask(ctx, ConfirmActionQuestion("action", "preview")); err != nil || ans.Choice != ChoiceReject {
		t.Fatalf("back-to-ask answer %v err=%v", ans.Choice, err)
	}
	if len(tr.asked) != 2 || tr.asked[1] != ConfirmAction {
		t.Fatalf("back-to-ask transport %v", tr.asked)
	}
}

// TestApprovalModePolicyNeverAutoKindsInBothModes is the mutable-mode version
// of the F8 matrix over every question kind: the four never-auto kinds reach
// the transport in BOTH modes, while every ordinary kind follows the mode.
func TestApprovalModePolicyNeverAutoKindsInBothModes(t *testing.T) {
	neverAuto := approvalModeNeverAutoKinds()
	if len(neverAuto) != 4 {
		t.Fatalf("never-auto list has %d kinds, want the documented four", len(neverAuto))
	}
	for _, kind := range allQuestionKinds() {
		for _, allSafe := range []bool{false, true} {
			tr := &scriptTransport{answer: Answer{Choice: ChoiceReject}}
			p := NewApprovalModePolicy(allSafe, tr)
			ans, err := p.Ask(context.Background(), Question{Kind: kind, Choices: []Choice{ChoiceApprove, ChoiceReject}})
			if err != nil {
				t.Fatal(err)
			}
			wantAsk := !allSafe || neverAuto[kind]
			if wantAsk {
				if len(tr.asked) != 1 || tr.asked[0] != kind || ans.Choice != ChoiceReject {
					t.Fatalf("%v all_safe=%v: asked %v answer %v, want the transport asked once with reject", kind, allSafe, tr.asked, ans.Choice)
				}
				continue
			}
			if len(tr.asked) != 0 || ans.Choice != ChoiceApprove {
				t.Fatalf("%v all_safe=%v: asked %v answer %v, want an auto approval", kind, allSafe, tr.asked, ans.Choice)
			}
		}
	}
}

// TestLegacyPolicySetModeIsNoop keeps the terminal/headless policy immutable:
// its approve-all remains the constructor predicate, and the page mode API
// cannot change it.
func TestLegacyPolicySetModeIsNoop(t *testing.T) {
	tr := &scriptTransport{answer: Answer{Choice: ChoiceReject}}
	p := NewPolicy(func() bool { return true }, tr)
	p.SetMode(false)
	if p.Mode() {
		t.Fatal("a legacy policy reported a page mode")
	}
	if ans, err := p.Ask(context.Background(), PlanApprovalQuestion("plan", "")); err != nil || ans.Choice != ChoiceApprove {
		t.Fatalf("legacy auto answer %v err=%v", ans.Choice, err)
	}
	if len(tr.asked) != 0 {
		t.Fatalf("legacy auto asked %v", tr.asked)
	}
}

// countingTransport is safe for the concurrency test below.
type countingTransport struct {
	asked atomic.Int64
}

func (c *countingTransport) Ask(context.Context, Question) (Answer, error) {
	c.asked.Add(1)
	return Answer{Choice: ChoiceReject}, nil
}

// TestApprovalModePolicyConcurrentSetModeAndAsk hammers SetMode against Ask (and
// the snapshots) from several goroutines. The race detector must stay clean, and
// every answer must be consistent: an auto approval never reached the transport,
// and a transport answer was never auto-approved.
func TestApprovalModePolicyConcurrentSetModeAndAsk(t *testing.T) {
	tr := &countingTransport{}
	p := NewApprovalModePolicy(false, tr)
	ctx := context.Background()
	var wg sync.WaitGroup
	const rounds = 200
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			p.SetMode(i%2 == 0)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			_ = p.Mode()
			_ = p.AutoApprove()
			p.SetMode(true)
			p.SetMode(false)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			before := tr.asked.Load()
			ans, err := p.Ask(ctx, PlanApprovalQuestion("plan", ""))
			after := tr.asked.Load()
			if err != nil {
				t.Errorf("ask %d: %v", i, err)
				return
			}
			askedNow := after > before
			switch {
			case ans.Choice == ChoiceApprove && askedNow:
				t.Errorf("auto approval #%d asked the transport", i)
				return
			case ans.Choice == ChoiceReject && !askedNow:
				t.Errorf("transport answer #%d without asking", i)
				return
			case ans.Choice != ChoiceApprove && ans.Choice != ChoiceReject:
				t.Errorf("unexpected answer %v", ans.Choice)
				return
			}
		}
	}()
	wg.Wait()
}
