package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/result"
)

// configData is the neutral data path for /config. The legacy runConfig wrapper
// renders the same items, so the frozen Step-0 bytes do not change.
func configData(ctx context.Context, env *Env, args []string) (result.Result, error) {
	_ = ctx
	path := config.DefaultPath()
	if env != nil && env.ConfigPath != "" {
		path = env.ConfigPath
	}
	var svc *configsvc.Service
	if env != nil {
		svc = env.ConfigSvc
	}
	if svc != nil {
		path = svc.Path()
	}
	sub := "path"
	if len(args) > 0 {
		sub = strings.ToLower(args[0])
	}
	switch sub {
	case "path":
		real := path
		var err error
		if svc != nil {
			real, err = svc.ResolvedPath()
		} else {
			real, err = config.RealPath(path)
		}
		if err != nil {
			return configError(err, 1), nil
		}
		return result.Result{Items: []result.Item{result.Text{Text: path + "\n" + real + "\n"}}}, nil
	case "show":
		if env == nil {
			return result.Result{ExitCode: 1}, nil
		}
		prof := env.Profile
		if svc != nil {
			if snap := svc.Snapshot(); snap.Name != "" {
				prof = snap
			}
		}
		text, err := prof.ShowYAML()
		if err != nil {
			return configError(fmt.Errorf("konsolai: %w", err), 1), nil
		}
		return result.Result{Items: []result.Item{result.Text{Text: text}}}, nil
	case "init":
		force := false
		fromCurrent := false
		for _, a := range args[1:] {
			switch a {
			case "--force":
				force = true
			case "--from-current":
				fromCurrent = true
			default:
				return configError(errConfigUsage, 2), nil
			}
		}
		var err error
		if svc != nil {
			if fromCurrent {
				err = svc.WriteCurrent(force)
			} else {
				err = svc.WriteInit(force)
			}
		} else if fromCurrent {
			err = config.WriteCurrent(path, force)
		} else {
			err = config.WriteInit(path, force)
		}
		if err != nil {
			return configError(fmt.Errorf("konsolai: %w", err), 1), nil
		}
		return result.Result{
			Items:       []result.Item{result.Text{Text: path + "\n"}},
			SideEffects: []result.SideEffect{{Kind: "config_write", Path: path}},
		}, nil
	case "validate":
		if svc != nil {
			if err := svc.Validate(); err != nil {
				return configError(err, 1), nil
			}
			return result.Result{Items: []result.Item{result.Text{Text: "ok\n"}}}, nil
		}
		f, err := config.Load(path)
		if err != nil {
			return configError(err, 1), nil
		}
		name := ""
		if env != nil {
			name = env.Profile.Name
		}
		if _, err := f.Resolve(name); err != nil {
			return configError(err, 1), nil
		}
		return result.Result{Items: []result.Item{result.Text{Text: "ok\n"}}}, nil
	case "diff":
		if svc != nil {
			text, err := svc.DiffText()
			if err != nil {
				return configError(err, 1), nil
			}
			return result.Result{Items: []result.Item{result.Text{Text: text}}}, nil
		}
		name := ""
		if env != nil {
			name = env.Profile.Name
		}
		text, err := config.DiffText(path, name)
		if err != nil {
			return configError(err, 1), nil
		}
		return result.Result{Items: []result.Item{result.Text{Text: text}}}, nil
	default:
		return configError(errConfigUsage, 2), nil
	}
}

var errConfigUsage = fmt.Errorf("usage: /config path|show|validate|diff|init [--force|--from-current]")

// configError is an error line on the error stream with the historical exit code.
func configError(err error, code int) result.Result {
	return result.Result{Items: []result.Item{result.Error{Text: err.Error()}}, ExitCode: code}
}
