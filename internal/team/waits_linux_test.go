package team

import (
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// The run knows when it waited for the user: at a question, and between a stop and the
// moment when the user lets it go on.
func TestWaits(t *testing.T) {
	const pause = 300 * time.Millisecond
	at := make(chan struct{})
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "Write."}), joins("true")},
		"a":      {func(a asked) llm.Message { close(at); <-a.gone; return llm.Message{} }},
	})
	b.user.answer = func(string, interaction.Question) interaction.Answer {
		time.Sleep(pause)
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	}
	b.cut(card("a"), at)
	time.Sleep(pause)
	b.script("a", write("a.txt", "a\n"), done("Done."))
	b.script(leadName, joins("true"))
	team, err := Reopen(t.Context(), b.opts)
	if err != nil {
		t.Fatal(err)
	}
	defer team.Close()
	b.goOn(team)
	board := team.Board()
	if len(board.Waits) != 2 || board.Waits[0].What != "" || board.Waits[1].What != leadName {
		t.Fatalf("%+v", board.Waits)
	}
	for _, one := range board.Waits {
		if long := one.To.Sub(one.From); long < pause || long > time.Minute {
			t.Errorf("%q waited %v", one.What, long)
		}
	}
	for _, one := range append(board.Tasks[0].Spans, board.Lead...) {
		if one.To.IsZero() {
			t.Errorf("a step has no end: %+v", one)
		}
	}
}

// A kill leaves steps without an end. They ended with the last word of the run.
func TestStoodSince(t *testing.T) {
	dir, ago := t.TempDir(), time.Now().Add(-time.Hour)
	s := &State{Began: ago, Lead: []Span{{What: "agreement", From: ago, To: ago}, {What: "check", From: ago}},
		Tasks: []*Task{{ID: "one", Spans: []Span{{From: ago}}}}, Waits: []Span{{What: "a", From: ago}}}
	if err := writeState(dir, s); err != nil {
		t.Fatal(err)
	}
	s.stoodSince(dir)
	if len(s.Lead) != 1 || s.Tasks[0].Spans[0].To.IsZero() || len(s.Waits) != 2 || s.Waits[0].To.IsZero() || s.Waits[1].What != "" {
		t.Errorf("%+v, %+v, %+v", s.Lead, s.Tasks[0].Spans, s.Waits)
	}
}
