package turn

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
)

// TestEffortPresetsMapExactly pins the three presets: low, medium (today's
// behaviour) and max.
func TestEffortPresetsMapExactly(t *testing.T) {
	prof := config.Builtin()
	lookup, act, build := prof.MaxStepsFor("lookup"), prof.MaxStepsFor("act"), prof.MaxStepsFor("build")

	low := effortPlanFor(EffortLow, prof)
	if low.think != ThinkNever || !low.mainOnly || low.agents || low.agentBudget != 50000 {
		t.Fatalf("low %+v", low)
	}
	for _, in := range []string{"lookup", "act", "build"} {
		if got := low.steps(prof, in); got != lookup {
			t.Fatalf("low steps %s = %d, want the lookup limit %d", in, got, lookup)
		}
	}

	med := effortPlanFor(EffortMedium, prof)
	if med.think != ThinkAuto || med.mainOnly || !med.agents || med.agentBudget != 100000 {
		t.Fatalf("medium %+v", med)
	}
	if med.steps(prof, "lookup") != lookup || med.steps(prof, "act") != act || med.steps(prof, "build") != build {
		t.Fatal("medium steps must be today's")
	}

	max := effortPlanFor(EffortMax, prof)
	if max.think != ThinkAlways || max.mainOnly || !max.agents || max.agentBudget != 200000 {
		t.Fatalf("max %+v", max)
	}
	if max.steps(prof, "lookup") != 2*lookup || max.steps(prof, "act") != 2*act || max.steps(prof, "build") != 2*build {
		t.Fatal("max steps must be doubled")
	}

	// The budgets follow agents.token_budget: low half, medium as set, max
	// double.
	prof.Agents.TokenBudget = 30000
	for preset, want := range map[string]int{EffortLow: 15000, EffortMedium: 30000, EffortMax: 60000} {
		if got := effortPlanFor(preset, prof).agentBudget; got != want {
			t.Fatalf("%s budget %d with agents.token_budget 30000, want %d", preset, got, want)
		}
	}
}

func TestParseEffortAndResolve(t *testing.T) {
	for in, want := range map[string]string{"low": "low", " MAX ": "max", "medium": "medium"} {
		if got, ok := ParseEffort(in); !ok || got != want {
			t.Fatalf("ParseEffort(%q) = %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "high", "none", "maximum"} {
		if _, ok := ParseEffort(bad); ok {
			t.Fatalf("ParseEffort(%q) accepted", bad)
		}
	}
	r := &Runner{}
	if got := r.EffectiveEffort(""); got != EffortMedium {
		t.Fatalf("default %q", got)
	}
	if err := r.SetSessionEffort("low"); err != nil {
		t.Fatal(err)
	}
	if got := r.EffectiveEffort(""); got != EffortLow {
		t.Fatalf("session %q", got)
	}
	if got := r.EffectiveEffort("max"); got != EffortMax {
		t.Fatalf("per turn %q", got)
	}
	if err := r.SetSessionEffort("huge"); err == nil {
		t.Fatal("bad session effort accepted")
	}
	if r.SessionEffort() != EffortLow {
		t.Fatal("a refused value changed the session effort")
	}
}

// TestEffortGatesScouts: with agents on, a low turn offers no scout tool, a
// max turn does, and the session preset applies when the turn sets none.
func TestEffortGatesScouts(t *testing.T) {
	offered := func(effort, session string) bool {
		model := &scoutModel{}
		r, _, dir := scoutRunner(t, model, &countConfirm{}, true)
		if session != "" {
			if err := r.SetSessionEffort(session); err != nil {
				t.Fatal(err)
			}
		}
		_ = r.RunTurn(context.Background(), Request{Text: "where is main", Intent: "lookup", Cwd: dir, New: true, Effort: effort})
		model.mu.Lock()
		defer model.mu.Unlock()
		if len(model.mainTools) == 0 {
			t.Fatal("no main call")
		}
		for _, name := range model.mainTools[0] {
			if name == "agent_spawn" {
				return true
			}
		}
		return false
	}
	if offered("low", "") {
		t.Fatal("low offered the scout tool")
	}
	if !offered("max", "") || !offered("", "") {
		t.Fatal("max or the default dropped the scout tool")
	}
	if offered("", "low") {
		t.Fatal("the session low preset offered the scout tool")
	}
	if !offered("medium", "low") {
		t.Fatal("the turn preset must win over the session's")
	}
}

// TestNextEffortIsOneShot: /effort sets the next turn only; the turn's own
// preset still wins, and the next turn after it is back on the session's.
func TestNextEffortIsOneShot(t *testing.T) {
	r := &Runner{}
	_ = r.SetSessionEffort("low")
	if err := r.SetNextEffort("max"); err != nil {
		t.Fatal(err)
	}
	if r.EffectiveEffort("") != EffortMax || r.NextEffort() != EffortMax {
		t.Fatal("next effort not shown")
	}
	if got := r.consumeEffort(""); got != EffortMax {
		t.Fatalf("consumed %q", got)
	}
	if r.EffectiveEffort("") != EffortLow || r.NextEffort() != "" {
		t.Fatal("next effort not cleared after one turn")
	}
	_ = r.SetNextEffort("max")
	if got := r.consumeEffort("medium"); got != EffortMedium || r.NextEffort() != "" {
		t.Fatalf("per turn %q, next %q", got, r.NextEffort())
	}
	if err := r.SetNextEffort("high"); err == nil {
		t.Fatal("bad next effort accepted")
	}
}
