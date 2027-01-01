package team

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

// The lead takes out a worker that the job does not need, without a question. The user still
// sees it on the board with the reason and what it made, and its own card keeps it.
func TestLeadRetiresAWorker(t *testing.T) {
	b := newBench(t, sample, map[string][]step{
		leadName: {
			agree("", nil),
			give(order{"id": "one", "worker": "a", "goal": "Write."}),
			do("team_retire", obj{"worker": "a", "why": "too early"}), // it has a task
			do("team_wait", obj{}),
			do("team_join", obj{"task": "one"}),
			do("team_retire", obj{"worker": "a", "why": "its part is done"}),
			do("team_retire", obj{"worker": "b", "why": "the last one"}),
			give(order{"id": "two", "worker": "a", "goal": "Again."}),
			joins("true"),
		},
		"a": {write("a.txt", "blue\n"), done("Done.")},
	})
	team := b.run(card("a", "b"))
	saw := strings.Join(b.model.results(leadName), "\n")
	for _, want := range []string{"a still has the task one. Join it or stop it first", "a is not in the team any more. What it made stays.", "b is the only worker"} {
		if !strings.Contains(saw, want) {
			t.Errorf("the lead did not see %q", want)
		}
	}
	if s := team.Snapshot(); len(s.Card.Workers) != 1 || len(s.File.Workers) != 2 || s.task("two") != nil {
		t.Errorf("the team now: %+v, the card of the user: %+v", s.Card.Workers, s.File.Workers)
	}
	members := team.Board().Members
	if last := members[len(members)-1]; len(members) != 3 || last.Name != "a" || last.State != "gone" || last.Why != "its part is done" || strings.Join(last.Files, " ") != "a.txt" {
		t.Errorf("the board: %+v", members)
	}
	for _, q := range b.user.asked {
		if q.Kind != interaction.KeepFiles {
			t.Errorf("asked about it: %s", q.Title)
		}
	}
	if readFile(t, b.project, "a.txt") != "blue\n" {
		t.Error("the work of the worker is lost")
	}
}

// A card that the user does not want changed has no such tool.
func TestFixedTeamKeepsItsWorkers(t *testing.T) {
	c := card("a", "b")
	c.Fixed = true
	for _, tool := range (&Team{}).leadTools(c) {
		if tool.Spec().Function.Name == "team_retire" {
			t.Error("the lead can take out a worker")
		}
	}
	if retireRule(c) != "" || retireRule(card("a")) != "" || retireRule(card("a", "b")) == "" {
		t.Error("the rule about it does not fit the card")
	}
}
