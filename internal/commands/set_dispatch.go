package commands

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/result"
)

// splitSetArgs removes the --session flag from /set arguments. The legacy
// dispatch and the data dispatch classify the same way.
func splitSetArgs(args []string) (session bool, rest []string) {
	rest = make([]string, 0, len(args))
	for _, a := range args {
		if a == "--session" {
			session = true
			continue
		}
		rest = append(rest, a)
	}
	return session, agentsSubKey(rest)
}

// agentsSubKey turns the /set agents level form, `agents <name> <value>`, into
// the key path form `agents.<name> <value>` both dispatch paths already route.
// The key agents.enabled from before agents.mode still works.
func agentsSubKey(rest []string) []string {
	if len(rest) > 0 && rest[0] == "agents.enabled" {
		rest = append([]string{"agents.mode"}, rest[1:]...)
		if len(rest) > 1 {
			switch strings.ToLower(rest[1]) {
			case "true", "yes":
				rest[1] = config.AgentsOn
			case "false", "no":
				rest[1] = config.AgentsOff
			}
		}
		return rest
	}
	if len(rest) < 2 || rest[0] != "agents" {
		return rest
	}
	name := strings.ToLower(rest[1])
	for _, sub := range config.AgentsSubNames {
		if name == sub {
			return append([]string{"agents." + sub}, rest[2:]...)
		}
	}
	return rest
}

// setPickerAllowed reports whether /set theme would open the interactive
// palette picker instead of describing the key.
func setPickerAllowed(env *Env) bool {
	return env != nil && env.InRepl && pickerInteractive()
}

// setUsesData reports whether /set arguments route to a scalar data leaf, so
// Dispatch can pick the data path by arguments. The interactive menu, the
// palette and model pickers, the secret prompts, the MCP add prompts, the
// default reset and the group show/usage forms stay on the terminal path.
func setUsesData(_ context.Context, env *Env, args []string) bool {
	_, rest := splitSetArgs(args)
	if len(rest) == 0 {
		return false
	}
	a := rest[1:]
	switch rest[0] {
	case "top_p", "approve", "trace", "stats", "badge", "banner", "highlight",
		"cursor", "memory", "language", "languages", "idle", "retention",
		"appearance", "welcome":
		return true
	case "theme":
		return len(a) > 0 || !setPickerAllowed(env)
	case "rag":
		return len(a) == 0 || a[0] != "reset-dim"
	case "steps", "budget", "think", "temperature", "plan", "elide", "ctx",
		"timeout", "web", "embed", "rerank", "database", "emoji":
		return setGroupUsesData(rest[0], a)
	case "key", "model", "mcp", "default", "effort":
		return false
	}
	k, _, ok := config.MatchKey(rest[0])
	if !ok {
		return true
	}
	if k.Secret {
		return true
	}
	if len(a) == 0 && k.Path == "ui.theme" && setPickerAllowed(env) {
		return false
	}
	return true
}

// setGroupUsesData classifies the grouped /set names: true only for the forms
// whose handler ends in a scalar data leaf, never the show/usage output.
func setGroupUsesData(name string, a []string) bool {
	switch name {
	case "steps":
		if len(a) == 0 {
			return false
		}
		if len(a) == 1 {
			return true
		}
		switch strings.ToLower(a[0]) {
		case "lookup", "act", "build":
			return true
		}
	case "budget":
		if len(a) >= 2 && setIntentName(a[0], "lookup", "act", "build", "lookup_analysis", "build_docs", "build_analysis") {
			return true
		}
	case "think":
		if len(a) == 1 {
			return true
		}
		if len(a) >= 2 && setIntentName(a[0], "answer", "lookup", "act", "build", "plan_think") {
			return true
		}
	case "temperature":
		if len(a) == 0 {
			return false
		}
		if len(a) == 1 {
			return true
		}
		if setIntentName(a[0], "answer", "lookup", "act", "build") {
			return true
		}
		if _, err := strconv.ParseFloat(a[0], 64); err == nil && len(a) >= 2 &&
			setIntentName(a[1], "answer", "lookup", "act", "build") {
			return true
		}
	case "plan":
		if len(a) >= 2 && setExactName(a[0], "act_low", "act_high", "build") {
			return true
		}
	case "elide":
		return len(a) == 2
	case "ctx":
		if len(a) >= 2 && setExactName(a[0], "warn", "hot") {
			return true
		}
	case "timeout":
		if len(a) >= 2 && setExactName(a[0], "shell", "model") {
			return true
		}
	case "web":
		return len(a) >= 1 && a[0] != "key"
	case "embed", "rerank", "database", "emoji":
		return true
	}
	return false
}

func setIntentName(got string, allowed ...string) bool {
	return setExactName(strings.ToLower(got), allowed...)
}

func setExactName(got string, allowed ...string) bool {
	for _, a := range allowed {
		if got == a {
			return true
		}
	}
	return false
}

// runSetData is the data path for the /set argument forms setUsesData accepts.
// It mirrors runSet's routing for those forms and returns the same bytes as
// items plus the terminal side effects the frontend executes.
func runSetData(_ context.Context, env *Env, args []string) (result.Result, error) {
	session, rest := splitSetArgs(args)
	if len(rest) == 0 {
		return result.Result{}, nil
	}
	a := rest[1:]
	switch rest[0] {
	case "top_p":
		return setOneResult(env, "llm.top_p", a, session)
	case "approve":
		return setOneResult(env, "agent.approve", a, session)
	case "trace":
		return setOneResult(env, "ui.trace", a, session)
	case "stats":
		return setOneResult(env, "ui.stats", a, session)
	case "badge":
		return setOneResult(env, "ui.badge", a, session)
	case "banner":
		return setOneResult(env, "ui.banner", a, session)
	case "highlight":
		return setOneResult(env, "ui.code_highlight", a, session)
	case "cursor":
		return setOneResult(env, "ui.cursor_color", a, session)
	case "memory":
		return setOneResult(env, "memory.enabled", a, session)
	case "language":
		return setOneResult(env, "language.mode", a, session)
	case "languages":
		return setOneResult(env, "language.languages", a, session)
	case "idle":
		return setOneResult(env, "memory.session_idle_minutes", a, session)
	case "retention":
		return setOneResult(env, "memory.retention_days", a, session)
	case "appearance":
		return setOneResult(env, "ui.appearance", a, session)
	case "welcome":
		return setOneResult(env, "ui.welcome", a, session)
	case "theme":
		return setOneResult(env, "ui.theme", a, session)
	case "rag":
		return setOneResult(env, "rag.enabled", a, session)
	case "steps":
		return setStepsData(env, a, session)
	case "budget":
		return setOneResult(env, "agent.explore_budget."+strings.ToLower(a[0]), a[1:], session)
	case "think":
		return setThinkData(env, a, session)
	case "temperature":
		return setTemperatureData(env, a, session)
	case "plan":
		return setOneResult(env, "agent.plan."+a[0], a[1:], session)
	case "elide":
		first, err := setOneResult(env, "context.elide_trigger", []string{a[0]}, session)
		if err != nil || first.ExitCode != 0 {
			return first, err
		}
		second, err := setOneResult(env, "context.elide_target", []string{a[1]}, session)
		first.Items = append(first.Items, second.Items...)
		first.SideEffects = append(first.SideEffects, second.SideEffects...)
		first.ExitCode = second.ExitCode
		return first, err
	case "ctx":
		path := map[string]string{"warn": "ui.ctx_warn_pct", "hot": "ui.ctx_hot_pct"}[a[0]]
		return setOneResult(env, path, a[1:], session)
	case "timeout":
		path := map[string]string{"shell": "tools.shell.default_timeout_sec", "model": "llm.idle_timeout_seconds"}[a[0]]
		return setOneResult(env, path, a[1:], session)
	case "web":
		switch a[0] {
		case "results", "search":
			return setOneResult(env, "tools.web."+a[0], a[1:], session)
		case "searxng_url":
			return setURLRoleData(env, "tools.web.searxng_url", a[1:], session)
		}
		return setOneResult(env, "tools.web.enabled", a, session)
	case "embed":
		return setURLRoleData(env, "roles.embed", a, session)
	case "rerank":
		return setURLRoleData(env, "roles.rerank", a, session)
	case "database":
		return setDatabaseData(env, a, session)
	case "emoji":
		return setEmojiData(env, a, session)
	}

	k, cands, ok := config.MatchKey(rest[0])
	if !ok {
		if len(cands) > 0 {
			return result.Result{Items: []result.Item{result.Text{Text: formatCandidates(cands)}}, ExitCode: 2}, nil
		}
		return result.Result{Items: []result.Item{result.Error{Text: fmt.Sprintf("unknown setting %q; try /set", rest[0])}}, ExitCode: 2}, nil
	}
	if k.Secret {
		return result.Result{Items: []result.Item{result.Error{Text: k.Path + " is a secret; set it with ~/.pgpass or the environment"}}, ExitCode: 2}, nil
	}
	if len(a) == 0 {
		return describeKeyResult(env, k), nil
	}
	if a[0] == "default" {
		return commitKeyResult(env, k, "", session, true)
	}
	return commitKeyResult(env, k, strings.Join(a, " "), session, false)
}

func setStepsData(env *Env, a []string, session bool) (result.Result, error) {
	if len(a) == 1 {
		return setOneResult(env, "agent.max_steps.act", a, session)
	}
	return setOneResult(env, "agent.max_steps."+strings.ToLower(a[0]), a[1:], session)
}

func setThinkData(env *Env, a []string, session bool) (result.Result, error) {
	if len(a) == 1 {
		return setOneResult(env, "agent.think_mode", a, session)
	}
	path := map[string]string{
		"answer":     "agent.think_answer",
		"lookup":     "agent.think_lookup",
		"act":        "agent.think_act",
		"build":      "agent.build_thinking",
		"plan_think": "agent.plan_think",
	}[strings.ToLower(a[0])]
	return setOneResult(env, path, a[1:], session)
}

func setTemperatureData(env *Env, a []string, session bool) (result.Result, error) {
	if len(a) == 1 {
		return setOneResult(env, "llm.temperature.answer", a, session)
	}
	if setIntentName(a[0], "answer", "lookup", "act", "build") {
		return setOneResult(env, "llm.temperature."+strings.ToLower(a[0]), a[1:], session)
	}
	return setOneResult(env, "llm.temperature."+strings.ToLower(a[1]), []string{a[0]}, session)
}

func setURLRoleData(env *Env, path string, a []string, session bool) (result.Result, error) {
	if len(a) == 0 {
		return setOneResult(env, path, nil, session)
	}
	if strings.EqualFold(a[0], "off") || a[0] == "default" {
		return commitKeyResult(env, mustKey(path), "", session, true)
	}
	return setOneResult(env, path, a, session)
}

func setDatabaseData(env *Env, a []string, session bool) (result.Result, error) {
	k := mustKey("database.url")
	if len(a) == 0 {
		return describeKeyResult(env, k), nil
	}
	if strings.EqualFold(a[0], "off") || a[0] == "default" {
		return commitKeyResult(env, k, "", session, true)
	}
	raw := strings.Join(a, " ")
	if configURLPassword(raw) {
		return result.Result{Items: []result.Item{result.Error{Text: "database is a string; a password is not allowed (use ~/.pgpass or KONSOLAI_DATABASE_URL)"}}, ExitCode: 2}, nil
	}
	return commitKeyResult(env, k, raw, session, false)
}

func setEmojiData(env *Env, a []string, session bool) (result.Result, error) {
	k := mustKey("ui.strip_emoji")
	if len(a) == 0 {
		on := "off"
		if !env.Profile.StripEmojiOn() {
			on = "on"
		}
		return result.Result{Items: []result.Item{
			result.Text{Text: "emoji " + on + "\n"},
			result.Text{Text: describeKey(env, k)},
		}}, nil
	}
	switch {
	case a[0] == "default":
		return commitKeyResult(env, k, "", session, true)
	case strings.EqualFold(a[0], "on"):
		return commitKeyResult(env, k, "false", session, false)
	case strings.EqualFold(a[0], "off"):
		return commitKeyResult(env, k, "true", session, false)
	}
	return result.Result{Items: []result.Item{result.Error{Text: "emoji is a bool; allowed: on, off"}}, ExitCode: 2}, nil
}
