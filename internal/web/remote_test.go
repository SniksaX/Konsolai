package web

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

type answerTransport struct {
	choice interaction.Choice
	asked  int
}

func (a *answerTransport) Ask(context.Context, interaction.Question) (interaction.Answer, error) {
	a.asked++
	return interaction.Answer{Choice: a.choice}, nil
}

func TestRemotePromptAsksAndMapsAnswer(t *testing.T) {
	for _, c := range []interaction.Choice{interaction.ChoiceYes, interaction.ChoiceNo} {
		tr := &answerTransport{choice: c}
		p := interaction.NewPolicy(nil, tr)
		ok, err := RemotePrompt(p)("api.example")
		if err != nil {
			t.Fatal(err)
		}
		if tr.asked != 1 {
			t.Fatalf("choice %v not asked", c)
		}
		if ok != (c == interaction.ChoiceYes) {
			t.Fatalf("choice %v mapped to %v", c, ok)
		}
	}
}

func TestRemotePromptNoTurnRefusesWithoutAsking(t *testing.T) {
	ok, err := RemotePrompt(nil)("api.example")
	if err != nil || ok {
		t.Fatalf("no active turn: %v %v", ok, err)
	}
}
