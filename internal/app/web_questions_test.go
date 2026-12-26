package app

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

type yesTransport struct{}

func (yesTransport) Ask(context.Context, interaction.Question) (interaction.Answer, error) {
	return interaction.Answer{Choice: interaction.ChoiceApprove}, nil
}

// The questions of the page reach the turn that stores them.
func TestWebConfirmerReportsItsQuestions(t *testing.T) {
	var got []interaction.Kind
	w := webConfirmer{ctx: context.Background, ask: interaction.NewPolicy(nil, yesTransport{})}
	w.OnAsked(func(a interaction.Asked) { got = append(got, a.Question.Kind) })
	if _, _, err := w.ConfirmSensitive("keep a?", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := w.AskQuestion(context.Background(), interaction.KeepFilesQuestion("keep?", "", nil)); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != interaction.SensitiveWrite || got[1] != interaction.KeepFiles {
		t.Errorf("reported %v", got)
	}
}
