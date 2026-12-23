package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// The wrapper around the terminal confirmer must not hide the questions that
// --yes and "all" never answer. Before, the code-running write fell back to the
// ordinary prompt and running a file written this turn was refused unasked.
func TestWrapperPassesEveryQuestionOn(t *testing.T) {
	keys := strings.NewReader("yyyyy")
	ui.SetKeyReader(func() (byte, error) { return keys.ReadByte() })
	defer ui.SetKeyReader(nil)
	var out bytes.Buffer
	inner := ui.NewInteractor(ui.InteractorOptions{AutoApprove: func() bool { return true }, Out: &out, Err: &out})
	c := &serviceHintConfirmer{Confirmer: inner, tty: true}

	if d, _, err := c.ConfirmSensitive("write Makefile", "+all:"); err != nil || d != interaction.Approve {
		t.Fatalf("sensitive: %v %v", d, err)
	}
	if d, _, err := c.ConfirmRunWritten("runs setup.sh", "bash setup.sh"); err != nil || d != interaction.Approve {
		t.Fatalf("run written: %v %v", d, err)
	}
	a, err := c.AskQuestion(context.Background(), interaction.HostCommandQuestion("needs the network", "npm ci"))
	if err != nil || a.Choice != interaction.ChoiceApprove {
		t.Fatalf("host command: %+v %v", a, err)
	}
	if keys.Len() != 2 {
		t.Fatalf("%d of 3 questions reached the user", 5-keys.Len())
	}

	// Piped text leaves the terminal, where the user still answers.
	c.tty = false
	defer func(f func() bool) { hasTerminal = f }(hasTerminal)
	hasTerminal = func() bool { return true }
	if a, err := c.AskQuestion(context.Background(), interaction.HostCommandQuestion("needs the network", "npm ci")); err != nil || a.Choice != interaction.ChoiceApprove {
		t.Fatalf("with piped text: %+v %v", a, err)
	}
	hasTerminal = func() bool { return false }
	if _, err := c.AskQuestion(context.Background(), interaction.HostCommandQuestion("needs the network", "npm ci")); !errors.Is(err, agent.ErrNobodyToAsk) {
		t.Fatalf("without a terminal: %v", err)
	}
	if keys.Len() != 1 {
		t.Fatal("a run without a terminal read an answer")
	}
}
