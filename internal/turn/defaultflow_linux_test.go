package turn

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
)

// A new config tries first, and one with plan_first plans. Where trying is not
// possible, the default plans as it always did and says nothing about it.
func TestDefaultFlow(t *testing.T) {
	e := boxEngine(t)
	for name, c := range map[string]struct {
		set func(b *boxTurn)
		try bool
		say string
	}{
		"new config":        {func(*boxTurn) {}, true, ""},
		"plan_first is set": {func(b *boxTurn) { b.flow = "plan_first" }, false, ""},
		"no sandbox":        {func(b *boxTurn) { b.engine = noEngine{} }, false, ""},
		"one-shot --yes":    {func(b *boxTurn) { b.yes = true }, false, ""},
		"document, --yes":   {func(b *boxTurn) { b.yes, b.text = true, "write a doc about a.txt" }, false, ""},
		"in_plan":           {func(b *boxTurn) { b.setup = setup(func(c *config.Config) { c.Agent.Approve = "in_plan" }) }, false, "approve is in_plan"},
		"sandbox off":       {func(b *boxTurn) { b.setup = setup(func(c *config.Config) { c.Safety.Sandbox = "off" }) }, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBoxTurn(t, e)
			b.setup = setup(func(*config.Config) {})
			c.set(b)
			if b.flow != "" {
				b.setup = nil
			}
			b.run()
			var said []string
			for _, e := range b.sink.snapshot() {
				if n, ok := e.(event.Notice); ok && strings.HasPrefix(n.Text, "plan first: ") {
					said = append(said, strings.TrimPrefix(n.Text, "plan first: "))
				}
			}
			if got := strings.Join(said, "\n"); got != c.say {
				t.Errorf("said %q, want %q", got, c.say)
			}
			if planned := strings.Contains(b.bodies[0], `"propose_plan"`); planned == c.try {
				t.Errorf("the model is offered a plan: %v", planned)
			}
			want := map[bool]string{true: "try_first", false: "plan_first"}[c.try]
			if row := b.flowRow(); row["flow"] != want {
				t.Errorf("flow row: %v", row)
			}
		})
	}
}

// setup gives the turn the flow of a config that does not name one.
func setup(change func(c *config.Config)) func(*Runner) {
	return func(r *Runner) {
		r.Profile.Agent.Flow = config.Builtin().Agent.Flow
		change(&r.Profile)
	}
}
