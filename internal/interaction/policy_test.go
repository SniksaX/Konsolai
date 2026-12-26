package interaction

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"
)

type scriptTransport struct {
	answer Answer
	err    error
	asked  []Kind
}

func (s *scriptTransport) Ask(_ context.Context, q Question) (Answer, error) {
	s.asked = append(s.asked, q.Kind)
	return s.answer, s.err
}

func TestPolicyAutoApprovesAcrossKinds(t *testing.T) {
	tr := &scriptTransport{answer: Answer{Choice: ChoiceReject}}
	p := NewPolicy(func() bool { return true }, tr)
	for _, kind := range []Kind{PlanApproval, OutsidePlan, SetConfirm} {
		ans, err := p.Ask(context.Background(), Question{Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		if ans.Choice != ChoiceApprove {
			t.Fatalf("%v auto answer %v", kind, ans.Choice)
		}
		if len(tr.asked) != 0 {
			t.Fatal("auto-approved question reached the transport")
		}
	}
}

func TestPolicyNeverAutoForRunWrittenAndSensitive(t *testing.T) {
	for _, kind := range []Kind{SensitiveWrite, RunWrittenFile} {
		tr := &scriptTransport{answer: Answer{Choice: ChoiceApproveAll}}
		p := NewPolicy(func() bool { return true }, tr)
		if _, err := p.Ask(context.Background(), Question{Kind: kind}); err != nil {
			t.Fatal(err)
		}
		if len(tr.asked) != 1 || tr.asked[0] != kind {
			t.Fatalf("%v bypassed the transport", kind)
		}
	}
}

func TestPolicyCancellationAndErrors(t *testing.T) {
	p := NewPolicy(nil, &scriptTransport{err: io.EOF})
	ans, err := p.Ask(context.Background(), Question{Kind: PlanApproval})
	if err != nil || !ans.Cancelled {
		t.Fatalf("EOF: %+v %v", ans, err)
	}
	p = NewPolicy(nil, &scriptTransport{err: context.Canceled})
	ans, err = p.Ask(context.Background(), Question{Kind: PlanApproval})
	if err != nil || !ans.Cancelled {
		t.Fatalf("cancel: %+v %v", ans, err)
	}
	boom := errors.New("boom")
	if _, err := NewPolicy(nil, &scriptTransport{err: boom}).Ask(context.Background(), Question{}); !errors.Is(err, boom) {
		t.Fatalf("error lost: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewPolicy(nil, &scriptTransport{}).Ask(ctx, Question{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("ctx error: %v", err)
	}
}

func TestPolicyApproveAllMemoryPerKind(t *testing.T) {
	p := NewPolicy(nil, &scriptTransport{answer: Answer{Choice: ChoiceApproveAll}})
	if _, err := p.Ask(context.Background(), Question{Kind: PlanApproval}); err != nil {
		t.Fatal(err)
	}
	if !p.ApprovedAll(PlanApproval) || p.ApprovedAll(SetConfirm) {
		t.Fatal("approve-all memory leaked across kinds")
	}
	p.ResetAll()
	if p.ApprovedAll(PlanApproval) {
		t.Fatal("reset kept approve-all")
	}
}

func TestNonInteractiveUsesPolicyRefusal(t *testing.T) {
	for _, yes := range []bool{false, true} {
		n := NewNonInteractive(yes)
		for _, kind := range []Kind{PlanApproval, SensitiveWrite, RunWrittenFile, RemoteConfirm} {
			ans, err := n.Ask(context.Background(), Question{Kind: kind})
			if err != nil {
				t.Fatal(err)
			}
			want := ChoiceReject
			if yes && kind != SensitiveWrite && kind != RunWrittenFile && kind != RemoteConfirm {
				want = ChoiceApprove
			}
			if ans.Choice != want {
				t.Fatalf("yes=%v %v: %v want %v", yes, kind, ans.Choice, want)
			}
		}
	}
}

// Only a question that a person saw is reported.
func TestPolicyReportsItsQuestions(t *testing.T) {
	var got []Asked
	tr := &scriptTransport{answer: Answer{Choice: ChoiceApprove}}
	p := NewPolicy(func() bool { return true }, tr)
	p.OnAsked(func(a Asked) { got = append(got, a) })
	for _, kind := range []Kind{PlanApproval, CheckRunning, KeepFiles} {
		if _, err := p.Ask(context.Background(), Question{Kind: kind, Title: "t"}); err != nil {
			t.Fatal(err)
		}
	}
	if len(got) != 1 || got[0].Question.Kind != KeepFiles || got[0].Answer.Choice != ChoiceApprove || got[0].Start.IsZero() {
		t.Fatalf("reported %+v", got)
	}
	p.OnAsked(nil)
	if _, err := p.Ask(context.Background(), Question{Kind: KeepFiles}); err != nil || len(got) != 1 {
		t.Fatalf("reported after the end: %+v, %v", got, err)
	}
	var none *Policy
	none.OnAsked(nil)
	none.Note(Question{}, time.Now(), Answer{}, nil)
}
