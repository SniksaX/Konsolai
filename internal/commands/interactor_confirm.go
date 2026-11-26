package commands

import (
	"context"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// confirmPort resolves the typed confirmation port for one command. nil means
// the caller keeps its historical terminal default.
func confirmPort(env *Env) interaction.Interactor {
	if env == nil {
		return nil
	}
	return env.Interactor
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
