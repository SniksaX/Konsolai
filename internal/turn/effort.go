package turn

import (
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/config"
)

// Effort presets (v0.9.0): how hard a turn works. medium is the behaviour
// before presets existed.
const (
	EffortLow    = "low"
	EffortMedium = "medium"
	EffortMax    = "max"
)

// Agent token budgets of the presets; medium keeps agents.token_budget.
const (
	effortLowAgentBudget = 10000
	effortMaxAgentBudget = 40000
)

// ParseEffort reads an effort preset: low, medium or max.
func ParseEffort(s string) (string, bool) {
	switch v := strings.ToLower(strings.TrimSpace(s)); v {
	case EffortLow, EffortMedium, EffortMax:
		return v, true
	}
	return "", false
}

// effortPlan is what one preset changes in a turn.
type effortPlan struct {
	preset string
	// think overrides the think mode; ThinkAuto keeps the configured one.
	think ThinkMode
	// mainOnly keeps every answer on the main model (no fast model).
	mainOnly bool
	// agents tells whether the scout tool may be offered (agents.enabled
	// still decides).
	agents      bool
	agentBudget int
	stepsLookup bool
	stepsFactor int
}

// effortPlanFor maps a preset exactly:
//
//	low:    main model, thinking off, steps = the lookup limit, agent budget 10000, no agents
//	medium: today's behaviour, agent budget agents.token_budget (20000)
//	max:    thinking on, steps doubled, agent budget 40000, agents allowed
func effortPlanFor(preset string, prof config.Config) effortPlan {
	switch preset {
	case EffortLow:
		return effortPlan{preset: EffortLow, think: ThinkNever, mainOnly: true, agentBudget: effortLowAgentBudget, stepsLookup: true, stepsFactor: 1}
	case EffortMax:
		return effortPlan{preset: EffortMax, think: ThinkAlways, agents: true, agentBudget: effortMaxAgentBudget, stepsFactor: 2}
	}
	return effortPlan{preset: EffortMedium, think: ThinkAuto, agents: true, agentBudget: prof.AgentsTokenBudget(), stepsFactor: 1}
}

// steps is the step limit of one intent under the preset.
func (p effortPlan) steps(prof config.Config, intent string) int {
	if p.stepsLookup {
		intent = "lookup"
	}
	f := p.stepsFactor
	if f < 1 {
		f = 1
	}
	return prof.MaxStepsFor(intent) * f
}

// SetSessionEffort sets the effort preset of this runner's session (/set
// effort), in memory. An unknown value is refused and changes nothing.
func (r *Runner) SetSessionEffort(s string) error {
	v, ok := ParseEffort(s)
	if !ok {
		return fmt.Errorf("effort must be low, medium or max, got %q", strings.TrimSpace(s))
	}
	r.effortMu.Lock()
	r.sessionEffort = v
	r.effortMu.Unlock()
	return nil
}

// SessionEffort is the session's preset, medium when none was set.
func (r *Runner) SessionEffort() string {
	if r == nil {
		return EffortMedium
	}
	r.effortMu.Lock()
	defer r.effortMu.Unlock()
	if r.sessionEffort == "" {
		return EffortMedium
	}
	return r.sessionEffort
}

// SetNextEffort sets the preset of the next turn only (REPL /effort).
func (r *Runner) SetNextEffort(s string) error {
	v, ok := ParseEffort(s)
	if !ok {
		return fmt.Errorf("effort must be low, medium or max, got %q", strings.TrimSpace(s))
	}
	r.effortMu.Lock()
	r.nextEffort = v
	r.effortMu.Unlock()
	return nil
}

// NextEffort is the preset waiting for the next turn, "" when none.
func (r *Runner) NextEffort() string {
	if r == nil {
		return ""
	}
	r.effortMu.Lock()
	defer r.effortMu.Unlock()
	return r.nextEffort
}

// EffectiveEffort is the preset a turn runs at: the turn's own (Request.Effort)
// when valid, else the one /effort set for the next turn, else the session's,
// else medium.
func (r *Runner) EffectiveEffort(perTurn string) string {
	if v, ok := ParseEffort(perTurn); ok {
		return v
	}
	if next := r.NextEffort(); next != "" {
		return next
	}
	return r.SessionEffort()
}

// consumeEffort is EffectiveEffort for a starting turn: it also clears the
// one-turn preset, used or not.
func (r *Runner) consumeEffort(perTurn string) string {
	v := r.EffectiveEffort(perTurn)
	r.effortMu.Lock()
	r.nextEffort = ""
	r.effortMu.Unlock()
	return v
}

// setTurnEffort records the running turn's preset for the status line.
func (r *Runner) setTurnEffort(preset string) {
	r.effortMu.Lock()
	r.effort = preset
	r.effortMu.Unlock()
}

// TurnEffort is the preset of the running (or last) turn; before any turn,
// the session's.
func (r *Runner) TurnEffort() string {
	if r == nil {
		return EffortMedium
	}
	r.effortMu.Lock()
	e := r.effort
	r.effortMu.Unlock()
	if e == "" {
		return r.SessionEffort()
	}
	return e
}
