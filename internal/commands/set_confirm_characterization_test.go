package commands

import (
	"errors"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/ui"
)

// charSetConfirm is one scripted answer for the /set confirmation seam. The
// interaction refactor routes Env.Confirm through an adapter; these tests pin
// how confirmReset reads a decision today.
type charSetConfirm struct {
	d   ui.Decision
	err error
}

func (c charSetConfirm) Confirm(string, string) (ui.Decision, string, error) {
	return c.d, "because", c.err
}

func (c charSetConfirm) ConfirmForced(string, string) (ui.Decision, string, error) {
	return c.Confirm("", "")
}

func TestIntegratorSetConfirmApprove(t *testing.T) {
	for _, d := range []ui.Decision{ui.Approve, ui.ApproveAll} {
		env := &Env{Confirm: charSetConfirm{d: d}}
		ok, err := confirmReset(env, "reset all?")
		if err != nil || !ok {
			t.Fatalf("%v: ok=%v err=%v", d, ok, err)
		}
	}
}

func TestIntegratorSetConfirmRejectAndQuit(t *testing.T) {
	for _, d := range []ui.Decision{ui.Reject, ui.Quit} {
		env := &Env{Confirm: charSetConfirm{d: d}}
		ok, err := confirmReset(env, "reset all?")
		if err != nil || ok {
			t.Fatalf("%v: ok=%v err=%v", d, ok, err)
		}
	}
}

func TestIntegratorSetConfirmErrorIsWrapped(t *testing.T) {
	env := &Env{Confirm: charSetConfirm{d: ui.Approve, err: errors.New("no tty")}}
	ok, err := confirmReset(env, "reset all?")
	if ok || err == nil || !strings.Contains(err.Error(), "commands: confirm") {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}
