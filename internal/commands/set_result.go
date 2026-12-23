package commands

import (
	"strings"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/result"
)

// The non-interactive /set paths return data: a key description or one config
// write's feedback. The interactive menu, secrets prompts, MCP add prompts and
// the model/mcp subcommands stay on their terminal path in set.go.

// describeKeyResult is the data path for one key's description.
func describeKeyResult(env *Env, k config.Key) result.Result {
	return result.Result{Items: []result.Item{result.Text{Text: describeKey(env, k)}}}
}

// setOneResult resolves and applies one scalar key operation. It mirrors setOne.
func setOneResult(env *Env, path string, args []string, session bool) (result.Result, error) {
	k, ok := config.KeyByPath(path)
	if !ok {
		return result.Result{Items: []result.Item{result.Error{Text: "unknown setting"}}, ExitCode: 2}, nil
	}
	if len(args) == 0 {
		return describeKeyResult(env, k), nil
	}
	if args[0] == "default" {
		return commitKeyResult(env, k, "", session, true)
	}
	return commitKeyResult(env, k, strings.Join(args, " "), session, false)
}

// commitKeyResult applies one key write and returns its feedback. The state
// mutation, the atomic comment-preserving file write and the live effects are
// exactly what the terminal path did; only the printed bytes become items.
func commitKeyResult(env *Env, k config.Key, raw string, session, remove bool) (result.Result, error) {
	if k.Secret && !remove && configURLPassword(raw) {
		return result.Result{Items: []result.Item{result.Error{Text: k.Path + " is a secret; a password is not allowed (use ~/.pgpass or the environment)"}}, ExitCode: 2}, nil
	}
	c := env.Profile
	if remove {
		k.ResetDefault(&c)
	} else if err := k.SetString(&c, raw); err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: err.Error()}}, ExitCode: 2}, nil
	}
	env.Profile = c
	if env.Runner != nil {
		env.Runner.Profile = c
		if k.Apply == config.ApplyNext || k.Apply == config.ApplyRestart {
			env.Runner.RebindNext = true
		}
	}
	if session {
		if env.Session == nil {
			env.Session = map[string]string{}
		}
		if remove {
			env.Session[k.Path] = "default"
		} else {
			env.Session[k.Path] = k.Present(c)
		}
	} else if env.ConfigSvc != nil {
		if _, _, err := env.ConfigSvc.Apply(configsvc.Change{Key: k.Path, Value: k.FileValue(c), Remove: remove}); err != nil {
			return result.Result{Items: []result.Item{result.Error{Text: err.Error()}}, ExitCode: 1}, nil
		}
	} else if err := config.SetFileKey(configPath(env), k.Path, k.FileValue(c), remove); err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: err.Error()}}, ExitCode: 1}, nil
	}
	applyLiveState(env, k)
	effects := liveSideEffects(env, k)
	items := []result.Item{result.Text{Text: k.ApplyPhrase() + "\n"}}
	if !session {
		if name, ok := k.EnvOverride(); ok {
			items = append(items, result.Notice{Level: result.LevelMuted, Text: "overridden by " + name + " in this shell"})
		}
	}
	return result.Result{Items: items, SideEffects: effects}, nil
}

// setOne keeps the historical signature for the interactive dispatch; it
// renders the data path.
func setOne(env *Env, path string, args []string, session bool) int {
	res, err := setOneResult(env, path, args, session)
	return renderCommandResult(env, res, err)
}

// commitKey keeps the historical signature for the interactive dispatch; it
// renders the data path.
func commitKey(env *Env, k config.Key, raw string, session, remove bool) int {
	res, err := commitKeyResult(env, k, raw, session, remove)
	return renderCommandResult(env, res, err)
}
