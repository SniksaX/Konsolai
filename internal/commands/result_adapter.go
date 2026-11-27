package commands

import (
	"fmt"

	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// renderCommandResult is the compatibility path for the legacy Run wrappers of
// migrated commands: the data function returns items, the wrapper renders them
// exactly like Dispatch does and returns the result exit code.
func renderCommandResult(env *Env, res result.Result, err error) int {
	if err != nil {
		fmt.Fprintln(env.errw(), err)
		return 1
	}
	ui.ApplyResultEffects(env.out(), res.SideEffects)
	renderer := ui.NewResultRenderer(ui.ResultOptions{Out: env.out(), Err: env.errw(), Plain: env.Plain})
	if err := renderer.Render(res); err != nil {
		fmt.Fprintln(env.errw(), err)
		return 1
	}
	return res.ExitCode
}
