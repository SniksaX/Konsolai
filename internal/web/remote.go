package web

import (
	"context"
	"fmt"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

// RemotePrompt adapts the active web interactor to the corestate remote-use
// hook. A nil interactor (no active turn) refuses without asking; the runtime
// remembers the real answer, including a refusal. The privacy rules
// (allow_remote=false) are applied before this hook is called.
func RemotePrompt(ask interaction.Interactor) func(host string) (bool, error) {
	return func(host string) (bool, error) {
		if ask == nil {
			return false, nil
		}
		q := interaction.Question{
			Kind:    interaction.RemoteConfirm,
			Title:   fmt.Sprintf("Allow remote model host %s?", host),
			Detail:  "The request leaves this machine for this host.",
			Choices: []interaction.Choice{interaction.ChoiceYes, interaction.ChoiceNo},
			Default: interaction.ChoiceNo,
		}
		ans, err := ask.Ask(context.Background(), q)
		if err != nil {
			return false, err
		}
		return ans.Decision() == interaction.Approve, nil
	}
}
