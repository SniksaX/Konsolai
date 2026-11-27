package commands

import (
	"context"
	"strings"

	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// helpData is the neutral data path for /help: one styled runs item per row,
// with the same computed padding as the terminal path's historical bytes.
func helpData(ctx context.Context, env *Env, _ []string) (result.Result, error) {
	_ = ctx
	cmds := Default().All()
	width := 0
	for _, c := range cmds {
		width = max(width, theme.DisplayWidth(commandNames(c)+helpArgs(c)))
	}
	items := make([]result.Item, 0, 2)
	var runs []result.Run
	for _, c := range cmds {
		names, args := commandNames(c), helpArgs(c)
		pad := strings.Repeat(" ", width-theme.DisplayWidth(names+args))
		runs = append(runs,
			result.Run{Text: "  "},
			result.Run{Text: names},
			result.Run{Text: args, Style: result.StyleMeta},
			result.Run{Text: pad},
			result.Run{Text: "  "},
			result.Run{Text: c.Summary, Style: result.StyleMuted},
			result.Run{Text: "\n"},
		)
	}
	items = append(items, result.Runs{Runs: runs})
	if env.InRepl {
		items = append(items, result.Runs{Runs: []result.Run{
			{Text: "\n"},
			{Text: "  "},
			{Text: "type / for the menu · ? on a row shows details · <required> [optional]", Style: result.StyleMuted},
			{Text: "\n"},
		}})
	}
	return result.Result{Items: items}, nil
}
