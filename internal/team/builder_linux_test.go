package team

import (
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

// reader is a card whose only worker makes notes and that has no room for another one.
func reader() Card {
	c := card("a")
	c.Workers[0].May, c.Limits.Workers, c.Lead.Effort = MayRead, 1, "low"
	return c
}

// A lead without a worker that changes files asks for one. After the yes it works like
// every other worker, and the card of the team gets it.
func TestLeadAsksForABuilder(t *testing.T) {
	b := newBench(t, sample, map[string][]step{
		leadName:  {do("team_builder", obj{}), agree("true", nil), give(order{"id": "one", "worker": "builder", "goal": "Write."}), joins("true")},
		"builder": {write("b.txt", "b\n"), done("Done.")},
	})
	var kept []Member
	b.opts.Builder = func(m *Member) { kept = append(kept, *m) }
	team := b.run(reader())
	b.status(team, map[string]Status{"one": Joined})
	if got := readFile(t, b.project, "b.txt"); got != "b\n" {
		t.Errorf("b.txt is %q", got)
	}
	q := b.user.asked[0]
	if q.Kind != interaction.HostCommand || q.Title != "The team sample-team has no worker that may change files. Add a builder?" ||
		!strings.Contains(q.Detail, "test, the model of the lead") || !strings.Contains(q.Detail, "2 workers, not 1") || !strings.Contains(q.Detail, "It stays in the team.") {
		t.Errorf("%+v", q)
	}
	want := Member{Name: "builder", Title: "Builder", Role: builderRole, Model: "test", Effort: "low", May: MayChange}
	if len(kept) != 1 || kept[0].Name != want.Name || kept[0].May != want.May || kept[0].Effort != want.Effort || kept[0].Role != want.Role || kept[0].Title != want.Title {
		t.Errorf("kept %+v", kept)
	}
	if c := team.Snapshot().Card; len(c.Workers) != 2 || c.Limits.Workers != 2 {
		t.Errorf("%+v", c)
	}
}

// After a no nothing changes, and the lead is not heard a second time.
func TestNoBuilder(t *testing.T) {
	b := newBench(t, sample, map[string][]step{leadName: {do("team_builder", obj{}), do("team_builder", obj{}), done("Nothing to do.")}})
	b.user.answer = func(string, interaction.Question) interaction.Answer {
		return interaction.Answer{Choice: interaction.ChoiceReject}
	}
	said := 0
	b.opts.Builder = func(m *Member) {
		if said++; m != nil {
			t.Errorf("a no brought %+v", m)
		}
	}
	team := b.run(reader())
	if got := b.model.results(leadName); len(b.user.asked) != 1 || said != 1 || len(got) < 2 || !strings.Contains(got[0], "said no") || !strings.Contains(got[1], "Do not ask again") {
		t.Errorf("%d questions, %d answers, %q", len(b.user.asked), said, got)
	}
	if c := team.Snapshot().Card; len(c.Workers) != 1 || c.Limits.Workers != 1 {
		t.Errorf("%+v", c)
	}
}

// Only a lead that needs a builder and may ask has the tool.
func TestWhoMayAskForABuilder(t *testing.T) {
	for name, change := range map[string]func(c *Card, o *Options){
		"yes":                  func(*Card, *Options) {},
		"a worker changes":     func(c *Card, _ *Options) { c.Workers[0].May = MayChange },
		"the card is fixed":    func(c *Card, _ *Options) { c.Fixed = true },
		"a no before":          func(_ *Card, o *Options) { o.NoBuilder = true },
		"nobody to ask":        func(_ *Card, o *Options) { o.Ask = nil },
		"a team without files": func(_ *Card, o *Options) { o.Project = "" },
	} {
		b := newBench(t, sample, map[string][]step{leadName: {done("Nothing to do.")}})
		c := reader()
		change(&c, &b.opts)
		b.run(c)
		first := b.model.calls(leadName)[0]
		has, alone := slices.Contains(first.Tools, "team_builder"), strings.Contains(first.Messages[0].Content, "so you write all files yourself")
		if has != (name == "yes") || has != strings.Contains(first.Messages[0].Content, "call team_builder") || alone != (name == "the card is fixed" || name == "a no before" || name == "nobody to ask") {
			t.Errorf("%s: tool %v, alone %v", name, has, alone)
		}
	}
}

func TestBuilderHasAFreeName(t *testing.T) {
	c := card("builder", "x")
	c.Workers[1].Title = "builder 2"
	if m := newBuilder(c); m.Name != "builder-3" || m.Title != "Builder 3" {
		t.Errorf("%+v", m)
	}
}
