package turn

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/team"
)

// newTeamLook is a team turn on a job with a page. look is what its conversation says about the look.
func newTeamLook(t *testing.T, reads bool) (b *boxTurn, look func() string) {
	b = newLookTurn(t, reads)
	setup := b.setup
	b.setup = func(r *Runner) {
		setup(r)
		r.Profile.Agent.Team, r.Profile.Agents.Mode = true, config.AgentsOff
		r.Profile.Models["near"] = config.Model{Endpoint: r.Client.Endpoint(), Model: "test", Context: 32768, Vision: &reads}
	}
	card := team.Card{Name: "shop", Goal: "A shop.", Lead: team.Member{Model: "near"}, Workers: []team.Member{{Name: "a", Role: "You help.", Model: "near"}}, Limits: team.Limits{Money: 1, Workers: 1, Tries: 1}}
	var last team.Board
	run := &TeamRun{Card: card, Board: func(b team.Board, _ string) { last = b }}
	b.request = func(q *Request) { q.Team, q.Attended, q.NoBadge = run, true, true }
	return b, func() string { return last.Look }
}

// The lead hears of the look also when it found nothing and its model reads no pictures:
// its report from before says that nobody looked.
func TestTeamHearsOfTheLook(t *testing.T) {
	for name, reads := range map[string]bool{"reads pictures": true, "reads no pictures": false} {
		t.Run(name, func(t *testing.T) {
			b, look := newTeamLook(t, reads)
			b.at(pick(interaction.ChoiceApprove, ""))
			const before, after = "The page is there. Not checked in an actual browser.", "The page is there. It was opened in a browser, and nobody clicked anything."
			b.run(write("w1", "index.html", pageGood), finishAt("f1", before, nil), finishAt("f2", after, nil))
			if b.res.ExitCode != 0 || len(b.last()) != 1 || len(b.bodies) != 3 {
				t.Fatalf("exit %d %s, asked %s, %d requests\n%s", b.res.ExitCode, b.res.Reason, b.user.kinds(), len(b.bodies), b.warnings())
			}
			has(t, "the request after the look", b.bodies[2], "untrusted_page", "that nobody opened the page in a browser")
			if n := strings.Count(b.bodies[2], "data:image/jpeg"); n != map[bool]int{true: 2}[reads] {
				t.Errorf("%d pictures", n)
			}
			if a := b.answers(); len(a) != 2 || a[1] != after {
				t.Errorf("answers %q", a)
			}
			if l := b.look(0); len(l.Views) != 2 || len(l.Views[0].Picture) == 0 {
				t.Errorf("the question has no pictures: %+v", l)
			}
			if got := look(); !strings.HasPrefix(got, "Looked at the page in a browser: ") {
				t.Errorf("the conversation says %q", got)
			}
		})
	}
}

// A short word after the look does not take the place of the report.
func TestTeamKeepsTheReport(t *testing.T) {
	for _, last := range []string{"Nothing to change.", "Fine."} {
		b, _ := newTeamLook(t, false)
		b.at(pick(interaction.ChoiceApprove, ""))
		const report = "The page is there, with bread and milk."
		b.run(write("w1", "index.html", pageGood), finishAt("f1", report, nil), finishAt("f2", last, nil))
		if a := b.answers(); len(a) != 1 || a[0] != report || b.res.Answer != report {
			t.Errorf("after %q: answers %q, result %q", last, a, b.res.Answer)
		}
	}
}

// Without a look the reason stands in the conversation of the team.
func TestTeamSaysWhyNobodyLooked(t *testing.T) {
	for name, one := range map[string]struct {
		calls  []llm.Message
		change func(*Runner)
		want   string
	}{
		"switched off": {[]llm.Message{write("w1", "index.html", pageGood)}, func(r *Runner) { r.Profile.Agent.Look = "off" }, "Nobody looked at the page: "},
		"no start":     {[]llm.Message{write("w1", "src/App.jsx", "export default () => null\n")}, nil, "Nobody looked at the page: nobody knows how to start the app"},
	} {
		t.Run(name, func(t *testing.T) {
			b, look := newTeamLook(t, false)
			if one.change != nil {
				setup := b.setup
				b.setup = func(r *Runner) { setup(r); one.change(r) }
			}
			b.at(pick(interaction.ChoiceApprove, ""))
			b.run(append(one.calls, finishAt("f1", "The page is there.", nil))...)
			if b.res.ExitCode != 0 || len(b.bodies) != 2 {
				t.Fatalf("exit %d %s, %d requests", b.res.ExitCode, b.res.Reason, len(b.bodies))
			}
			if got := look(); !strings.HasPrefix(got, one.want) {
				t.Errorf("the conversation says %q", got)
			}
		})
	}
}
