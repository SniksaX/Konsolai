package commands

import (
	"context"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// confirmPort resolves the typed port a command asks without a terminal.
// Env.Interactor wins; Env.Confirm is the documented legacy fallback used by
// pre-Interactor callers and tests. nil means the caller keeps its historical
// terminal default.
func confirmPort(env *Env) interaction.Interactor {
	if env == nil {
		return nil
	}
	if env.Interactor != nil {
		return env.Interactor
	}
	if env.Confirm != nil {
		return legacyInteractor{conf: env.Confirm}
	}
	return nil
}

// legacyConfirmerPort resolves only the legacy confirmer. /index uses it to
// keep the historical per-frontend condition: a prompt happens only when the
// legacy confirmer is installed, exactly as before the typed port existed.
func legacyConfirmerPort(env *Env) interaction.Interactor {
	if env == nil || env.Confirm == nil {
		return nil
	}
	return legacyInteractor{conf: env.Confirm}
}

// legacyInteractor adapts Env.Confirm to the typed seam. Only this mapping
// knows the historical terminal decision; it goes away with Env.Confirm.
type legacyInteractor struct{ conf legacyConfirmer }

func (l legacyInteractor) Ask(_ context.Context, q interaction.Question) (interaction.Answer, error) {
	d, _, err := l.conf.Confirm(q.Title, q.Detail)
	if err != nil {
		return interaction.Answer{}, err
	}
	return interaction.Answer{Choice: legacyChoice(d)}, nil
}

func legacyChoice(d ui.Decision) interaction.Choice {
	switch d {
	case ui.Approve:
		return interaction.ChoiceApprove
	case ui.ApproveAll:
		return interaction.ChoiceApproveAll
	case ui.Reject:
		return interaction.ChoiceReject
	default:
		return interaction.ChoiceQuit
	}
}

// askConfirm asks one typed question through the port. Reset keeps the
// historical per-invocation approve-all scope of command prompts.
func askConfirm(ctx context.Context, port interaction.Interactor, q interaction.Question) (interaction.Decision, error) {
	if r, ok := port.(interface{ Reset() }); ok {
		r.Reset()
	}
	ans, err := port.Ask(ctx, q)
	if err != nil {
		return interaction.Cancelled, err
	}
	return ans.Decision(), nil
}

// terminalConfirmPort returns a fresh terminal interactor: the same fresh
// ui.Prompter(false) the commands opened before the typed port existed.
func terminalConfirmPort() interaction.Interactor {
	return ui.NewInteractor(ui.InteractorOptions{})
}
