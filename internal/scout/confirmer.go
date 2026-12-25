package scout

import (
	"sync"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

// RefusedReason is the reason a scout's refused action carries back to it.
const RefusedReason = "sub-agents are read-only: this action is refused without asking"

// Confirmer is the scout's confirmation port. It never asks anyone: every
// question the agent loop would put to the user is answered Reject, so only
// read-only actions (which the loop never confirms) can run. A scout never
// receives the parent's confirmer or its approve-all state; it always gets a
// fresh Confirmer.
type Confirmer struct {
	mu      sync.Mutex
	refused int
}

func (c *Confirmer) refuse() (interaction.Decision, string, error) {
	c.mu.Lock()
	c.refused++
	c.mu.Unlock()
	return interaction.Reject, RefusedReason, nil
}

// Refused is how many actions this confirmer refused.
func (c *Confirmer) Refused() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.refused
}

// Confirm refuses a confirmable action.
func (c *Confirmer) Confirm(string, string) (interaction.Decision, string, error) {
	return c.refuse()
}

// ConfirmForced refuses an action that would ignore approve-all.
func (c *Confirmer) ConfirmForced(string, string) (interaction.Decision, string, error) {
	return c.refuse()
}

// ConfirmPlan refuses a plan; scouts have no plan tool, so this never runs.
func (c *Confirmer) ConfirmPlan(string, string) (interaction.Decision, string, error) {
	return c.refuse()
}

// ConfirmSensitive refuses a code-running write.
func (c *Confirmer) ConfirmSensitive(string, string) (interaction.Decision, string, error) {
	return c.refuse()
}

// ConfirmRunWritten refuses a run of a file written earlier in the turn.
func (c *Confirmer) ConfirmRunWritten(string, string) (interaction.Decision, string, error) {
	return c.refuse()
}
