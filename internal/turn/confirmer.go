package turn

import (
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// prompterConfirmer adapts the terminal prompter to the neutral confirmer
// contract. The prompt bytes stay the Prompter's own; only the decision type
// changes, and Cancel keeps the turn's context-cancel ownership.
type prompterConfirmer struct{ p *ui.Prompter }

func (c prompterConfirmer) Confirm(summary, preview string) (interaction.Decision, string, error) {
	d, reason, err := c.p.Confirm(summary, preview)
	return neutralDecision(d), reason, err
}

func (c prompterConfirmer) ConfirmForced(summary, preview string) (interaction.Decision, string, error) {
	d, reason, err := c.p.ConfirmForced(summary, preview)
	return neutralDecision(d), reason, err
}

// Cancel aborts the live prompt when the turn context is cancelled.
func (c prompterConfirmer) Cancel() { c.p.Cancel() }

// neutralDecision maps the terminal decision onto the neutral one, mirroring
// the equivalence table pinned in internal/ui.
func neutralDecision(d ui.Decision) interaction.Decision {
	switch d {
	case ui.Approve:
		return interaction.Approve
	case ui.ApproveAll:
		return interaction.ApproveAll
	case ui.Reject:
		return interaction.Reject
	default:
		return interaction.Quit
	}
}
