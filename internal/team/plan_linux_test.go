package team

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

func plan(questions ...obj) step {
	return do("team_plan", obj{"plan": "One page to load the app.\nIt has three parts.", "questions": questions})
}

// The lead of a team can ask before the work starts, and the answers count as asked.
func TestPlanFirst(t *testing.T) {
	b := newBench(t, sample, map[string][]step{
		leadName: {
			agree("", nil),
			plan(obj{"question": "How many pages?", "options": []string{"Three", "One", "Five"}}, obj{"question": "Which colours?", "options": []string{"Dark", "Light", "Both"}}, obj{"question": "Any words?", "options": []string{"a", "b", "c"}}),
			plan(obj{"question": "Again?", "options": []string{"a", "b", "c"}}),
			give(order{"id": "one", "worker": "a", "goal": "Make it."}), joins("true"),
		},
		"a": {write("a.txt", "a\n"), done("Done.")},
	})
	answers := []interaction.Answer{{Choice: interaction.ChoiceOption1}, {Choice: interaction.ChoiceOption4, Text: "Green"}, {Choice: interaction.ChoiceSkip}}
	var asked []interaction.Question
	b.user.answer = func(_ string, q interaction.Question) interaction.Answer {
		if q.Kind != interaction.Clarify {
			return interaction.Answer{Choice: interaction.ChoiceApprove}
		}
		asked = append(asked, q)
		return answers[len(asked)-1]
	}
	team := b.start(card("a"))
	b.goOn(team)
	if len(asked) != 3 || asked[0].Detail != "One page to load the app.\nIt has three parts." || asked[1].Detail != "" {
		t.Fatalf("the user saw %+v", asked)
	}
	saw := strings.Join(b.model.results(leadName), "\n")
	for _, want := range []string{"The request is short", "- How many pages? Three", "- Which colours? Green", "- Any words? The user gave no answer", "saw a plan for this message already", "- The plan: One page"} {
		if !strings.Contains(saw, want) {
			t.Errorf("the lead did not see %q in %s", want, saw)
		}
	}
	b.status(team, map[string]Status{"one": Joined})
}

// A cancel of the question is like Stop, and a long request needs no note.
func TestPlanCancelled(t *testing.T) {
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), plan(obj{"question": "How many pages?", "options": []string{"Three", "One", "Five"}}), done("It must not come so far.")},
	})
	b.user.answer = func(string, interaction.Question) interaction.Answer { return interaction.Answer{Cancelled: true} }
	team := b.start(card("a"))
	if err := team.Run(t.Context(), strings.Repeat("Make this page just so. ", 12), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("the turn ended with %v", err)
	}
	if saw := strings.Join(b.model.results(leadName), "\n"); strings.Contains(saw, "The request is short") {
		t.Errorf("a long request was called short: %s", saw)
	}
	if team.Snapshot().Closed {
		t.Error("the run is over")
	}
}
