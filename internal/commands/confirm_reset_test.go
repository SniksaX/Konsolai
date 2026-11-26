package commands

import (
	"errors"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/interaction/fake"
	"github.com/SniksaX/Konsolai/internal/ui"
)

type fakeConfirmer struct {
	decision ui.Decision
	err      error
	called   int
}

func (f *fakeConfirmer) Confirm(summary, preview string) (ui.Decision, string, error) {
	f.called++
	return f.decision, "", f.err
}

func (f *fakeConfirmer) ConfirmForced(summary, preview string) (ui.Decision, string, error) {
	f.called++
	return f.decision, "", f.err
}

// TestConfirmResetUsesInteractor pins the typed /set confirmation seam.
func TestConfirmResetUsesInteractor(t *testing.T) {
	cases := []struct {
		name string
		ans  interaction.Answer
		want bool
	}{
		{"approve", interaction.Answer{Choice: interaction.ChoiceApprove}, true},
		{"approve-all", interaction.Answer{Choice: interaction.ChoiceApproveAll}, true},
		{"reject", interaction.Answer{Choice: interaction.ChoiceReject}, false},
		{"cancelled", interaction.Answer{Cancelled: true}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := fake.New(tc.ans)
			env := &Env{Interactor: f}
			ok, err := confirmReset(env, "reset every key?")
			if err != nil {
				t.Fatal(err)
			}
			if ok != tc.want {
				t.Fatalf("confirm %v want %v", ok, tc.want)
			}
			q, asked := f.LastQuestion()
			if !asked || q.Kind != interaction.SetConfirm || q.Title != "reset every key?" {
				t.Fatalf("question %+v", q)
			}
			if f.Resets() != 1 {
				t.Fatalf("resets %d, want 1 per invocation", f.Resets())
			}
		})
	}
}

func TestConfirmResetInteractorError(t *testing.T) {
	boom := errors.New("boom")
	f := fake.NewSteps(fake.Step{Error: boom})
	_, err := confirmReset(&Env{Interactor: f}, "reset?")
	if err == nil || !errors.Is(err, boom) || !strings.Contains(err.Error(), "commands: confirm") {
		t.Fatalf("error %v", err)
	}
}

// TestConfirmResetFallsBackToConfirm keeps the old agent.Confirmer path when
// no typed interactor is installed.
func TestConfirmResetFallsBackToConfirm(t *testing.T) {
	conf := &fakeConfirmer{decision: ui.Approve}
	ok, err := confirmReset(&Env{Confirm: conf}, "reset?")
	if err != nil || !ok || conf.called != 1 {
		t.Fatalf("ok=%v err=%v called=%d", ok, err, conf.called)
	}
	conf = &fakeConfirmer{decision: ui.Reject}
	ok, err = confirmReset(&Env{Confirm: conf}, "reset?")
	if err != nil || ok || conf.called != 1 {
		t.Fatalf("ok=%v err=%v called=%d", ok, err, conf.called)
	}
}
