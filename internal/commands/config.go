package commands

import (
	"context"
)

// runConfig is the compatibility wrapper for the legacy Run field. The data
// path is configData; Dispatch prefers Command.RunResult.
func runConfig(ctx context.Context, env *Env, args []string) int {
	res, err := configData(ctx, env, args)
	return renderCommandResult(env, res, err)
}
