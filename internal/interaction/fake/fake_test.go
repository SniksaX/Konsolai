package fake

import (
	"context"
	"errors"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

func TestScriptedAnswersAndRecording(t *testing.T) {
	f := New(
		interaction.Answer{Choice: interaction.ChoiceApprove},
		interaction.Answer{Cancelled: true},
	)
	q := interaction.PlanApprovalQuestion("plan", "preview")
	for _, want := range []interaction.Decision{interaction.Approve, interaction.Cancelled} {
		ans, err := f.Ask(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		if ans.Decision() != want {
			t.Fatalf("decision %v want %v", ans.Decision(), want)
		}
	}
	if _, err := f.Ask(context.Background(), q); !errors.Is(err, ErrExhausted) {
		t.Fatalf("exhausted: %v", err)
	}
	if len(f.Questions()) != 3 {
		t.Fatalf("recorded %d", len(f.Questions()))
	}
	if last, ok := f.LastQuestion(); !ok || last.Kind != interaction.PlanApproval {
		t.Fatalf("last %+v", last)
	}
	f.Reset()
	if f.Resets() != 1 {
		t.Fatalf("resets %d", f.Resets())
	}
}

func TestScriptedErrorsAndCallback(t *testing.T) {
	boom := errors.New("boom")
	f := NewSteps(Step{Error: boom})
	if _, err := f.Ask(context.Background(), interaction.SetConfirmQuestion("s")); !errors.Is(err, boom) {
		t.Fatalf("error %v", err)
	}
	f.OnAsk(func(q interaction.Question) (interaction.Answer, error) {
		if q.Kind != interaction.RemoteConfirm {
			t.Fatalf("kind %v", q.Kind)
		}
		return interaction.Answer{Choice: interaction.ChoiceYes}, nil
	})
	ans, err := f.Ask(context.Background(), interaction.RemoteConfirmQuestion("h"))
	if err != nil || ans.Decision() != interaction.Approve {
		t.Fatalf("%v %v", ans.Decision(), err)
	}
}
