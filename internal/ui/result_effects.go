package ui

import (
	"io"

	cmdresult "github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// ApplyResultEffects runs the terminal side effects a data result reports. It
// is the frontend half of a data command: the command returns the effect, the
// terminal executor writes the bytes.
func ApplyResultEffects(out io.Writer, effects []cmdresult.SideEffect) {
	for _, e := range effects {
		switch e.Kind {
		case cmdresult.SideEffectCursorColor:
			if e.Detail == "on" {
				theme.ApplyCursor(out)
			}
		}
	}
}
