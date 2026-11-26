package commands

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// charSetConfirm is one scripted answer for the /set confirmation seam: the
// typed interactor script that replaced the historical Env.Confirm fallback.
// These tests pin how confirmReset reads a decision.
type charSetConfirm struct {
	d   ui.Decision
	err error
}

func (c charSetConfirm) Ask(context.Context, interaction.Question) (interaction.Answer, error) {
	if c.err != nil {
		return interaction.Answer{}, c.err
	}
	switch c.d {
	case ui.Approve:
		return interaction.Answer{Choice: interaction.ChoiceApprove}, nil
	case ui.ApproveAll:
		return interaction.Answer{Choice: interaction.ChoiceApproveAll}, nil
	case ui.Reject:
		return interaction.Answer{Choice: interaction.ChoiceReject}, nil
	default:
		return interaction.Answer{Choice: interaction.ChoiceQuit}, nil
	}
}

func TestIntegratorSetConfirmApprove(t *testing.T) {
	for _, d := range []ui.Decision{ui.Approve, ui.ApproveAll} {
		env := &Env{Interactor: charSetConfirm{d: d}}
		ok, err := confirmReset(env, "reset all?")
		if err != nil || !ok {
			t.Fatalf("%v: ok=%v err=%v", d, ok, err)
		}
	}
}

func TestIntegratorSetConfirmRejectAndQuit(t *testing.T) {
	for _, d := range []ui.Decision{ui.Reject, ui.Quit} {
		env := &Env{Interactor: charSetConfirm{d: d}}
		ok, err := confirmReset(env, "reset all?")
		if err != nil || ok {
			t.Fatalf("%v: ok=%v err=%v", d, ok, err)
		}
	}
}

func TestIntegratorSetConfirmErrorIsWrapped(t *testing.T) {
	env := &Env{Interactor: charSetConfirm{d: ui.Approve, err: errors.New("no tty")}}
	ok, err := confirmReset(env, "reset all?")
	if ok || err == nil || !strings.Contains(err.Error(), "commands: confirm") {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}
