package app

import "github.com/SniksaX/Konsolai/internal/interaction"

// OnAsked implements interaction.Watched, so that a turn can store the questions
// of the page.
func (w webConfirmer) OnAsked(fn func(interaction.Asked)) {
	if ask, ok := w.ask.(interaction.Watched); ok {
		ask.OnAsked(fn)
	}
}
