package ui

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

const (
	reviewTextPrompt = "what should change (empty goes back): "
	skipHint         = "checking the result again (Ctrl+C skips only this check): "
)

// askReview shows the whole change and reads one answer. An unreadable line
// asks again: the work of the turn must not get lost through a typing error.
func (i *Interactor) askReview(q interaction.Question, out io.Writer, read func(prompt string) (string, error)) (interaction.Answer, error) {
	if q.Diff != "" {
		fmt.Fprint(out, ColorDiff(strings.TrimSuffix(q.Diff, "\n"))+"\n\n")
	}
	if q.Detail != "" {
		fmt.Fprint(out, q.Detail+"\n\n")
	}
	fmt.Fprint(out, "? "+q.Title+"\n")
	var options []string
	for _, o := range []struct {
		choice interaction.Choice
		text   string
	}{
		{interaction.ChoiceApprove, "[y] keep all"},
		{interaction.ChoiceChange, "[c] change something"},
		{interaction.ChoiceContinue, "[g] go on"},
		{interaction.ChoiceReject, "[n] keep nothing"},
	} {
		if q.ChoiceAllowed(o.choice) {
			options = append(options, o.text)
		}
	}
	prompt := strings.Join(options, ", ") + ": "
	for {
		line, err := read(prompt)
		if err != nil {
			return interaction.Answer{}, err
		}
		choice := interaction.Choice("")
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
			choice = interaction.ChoiceApprove
		case "c", "change":
			choice = interaction.ChoiceChange
		case "g", "go", "go on", "continue":
			choice = interaction.ChoiceContinue
		case "n", "no":
			choice = interaction.ChoiceReject
		}
		if choice == "" || !q.ChoiceAllowed(choice) {
			continue
		}
		if choice != interaction.ChoiceChange {
			return interaction.Answer{Choice: choice}, nil
		}
		text, err := read(reviewTextPrompt)
		if err != nil {
			return interaction.Answer{}, err
		}
		if text, err = q.ValidateText(choice, text); err == nil {
			return interaction.Answer{Choice: choice, Text: text}, nil
		}
	}
}

// WatchCheck implements agent.CheckWatcher: Ctrl+C skips the check.
func (i *Interactor) WatchCheck(ctx context.Context, command string) bool {
	out := i.opts.Err
	if out == nil {
		out = os.Stderr
	}
	fmt.Fprintln(out, Current().Muted(skipHint+strings.Join(strings.Fields(command), " ")))
	skipped := make(chan struct{})
	defer SkipOnInterrupt(func() { close(skipped) })()
	select {
	case <-skipped:
		return true
	case <-ctx.Done():
		return false
	}
}
