package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Keys returns a copy of the setting table.
func Keys() []Key {
	out := make([]Key, len(keyTable))
	copy(out, keyTable)
	return out
}

// KeyByPath returns the leaf for an exact path.
func KeyByPath(path string) (Key, bool) {
	for i := range keyTable {
		if keyTable[i].Path == path {
			return keyTable[i], true
		}
	}
	return Key{}, false
}

// MatchKey resolves a /set name: an exact path, an exact friendly name,
// or a unique suffix. Several matches come back as candidates.
func MatchKey(query string) (Key, []Key, bool) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return Key{}, nil, false
	}
	if k, ok := KeyByPath(q); ok {
		return k, nil, true
	}
	var named []Key
	for i := range keyTable {
		if strings.EqualFold(keyTable[i].Name, q) {
			named = append(named, keyTable[i])
		}
	}
	if len(named) == 1 {
		return named[0], nil, true
	}
	if len(named) > 1 {
		return Key{}, named, false
	}
	var suffix []Key
	for i := range keyTable {
		k := keyTable[i]
		last := k.Path
		if i := strings.LastIndex(k.Path, "."); i >= 0 {
			last = k.Path[i+1:]
		}
		if strings.EqualFold(last, q) || strings.HasSuffix(strings.ToLower(k.Path), "."+q) {
			suffix = append(suffix, k)
		}
	}
	if len(suffix) == 1 {
		return suffix[0], nil, true
	}
	if len(suffix) > 1 {
		return Key{}, suffix, false
	}
	return Key{}, nil, false
}

// SetString validates raw and stores it on c.
func (k Key) SetString(c *Config, raw string) error {
	norm, err := k.Normalize(raw)
	if err != nil {
		return err
	}
	if err := k.setFromString(c, norm); err != nil {
		return err
	}
	if err := k.validate(*c); err != nil {
		return err
	}
	return validateConfig(*c)
}

// Normalize turns a /set token into the stored scalar.
func (k Key) Normalize(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	kind := k.kindName()
	switch k.Kind {
	case KindBool:
		switch strings.ToLower(raw) {
		case "on", "true", "yes":
			return "true", nil
		case "off", "false", "no":
			return "false", nil
		default:
			return "", fmt.Errorf("%s is a bool; allowed: on, off", k.label())
		}
	case KindEnum, KindString:
		if k.Path == "ui.theme" {
			if name, ok := ResolveTheme(raw); ok {
				return name, nil
			}
			return "", fmt.Errorf("%s is an enum; allowed: %s", k.label(), strings.Join(ThemeNames, ", "))
		}
		if len(k.Allowed) > 0 {
			for _, a := range k.Allowed {
				if strings.EqualFold(raw, a) {
					return a, nil
				}
			}
			return "", fmt.Errorf("%s is an enum; allowed: %s", k.label(), strings.Join(k.Allowed, ", "))
		}
		return raw, nil
	case KindInt, KindDurationMS:
		n, err := strconv.Atoi(raw)
		if err != nil {
			return "", fmt.Errorf("%s is a %s; allowed: an integer", k.label(), kind)
		}
		return strconv.Itoa(n), nil
	case KindFloat:
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return "", fmt.Errorf("%s is a float; allowed: a number", k.label())
		}
		return strconv.FormatFloat(f, 'g', -1, 64), nil
	case KindList:
		return raw, nil
	default:
		return "", fmt.Errorf("%s is a %s", k.label(), kind)
	}
}

func (k Key) label() string {
	if k.Name != "" && !strings.Contains(k.Name, " ") {
		return k.Name
	}
	return k.Path
}

// KindName is string, bool, int, float, duration_ms, list, or enum.
func (k Key) KindName() string { return k.kindName() }

func (k Key) kindName() string {
	switch k.Kind {
	case KindBool:
		return "bool"
	case KindInt:
		return "int"
	case KindFloat:
		return "float"
	case KindDurationMS:
		return "duration_ms"
	case KindList:
		return "list"
	case KindEnum:
		return "enum"
	default:
		return "string"
	}
}

// Present is the value as YAML text, for display. It quotes a string such as
// "off", so the file gets FileValue.
func (k Key) Present(c Config) string { return k.present(c, false) }

// FileValue is the scalar for SetFileKey, which quotes it itself where needed.
func (k Key) FileValue(c Config) string {
	if k.Kind == KindString || k.Kind == KindEnum {
		return k.GetStr(c)
	}
	return k.Present(c)
}

// ApplyPhrase is the /set confirmation.
func (k Key) ApplyPhrase() string {
	switch k.Apply {
	case ApplyNext:
		return "from the next turn"
	case ApplyRestart:
		return "after restart"
	default:
		return "applied now"
	}
}

// ResetDefault copies the built-in value of this key onto c.
func (k Key) ResetDefault(c *Config) {
	b := Builtin()
	switch k.Kind {
	case KindString, KindEnum:
		k.SetStr(c, k.GetStr(b))
	case KindBool:
		k.SetBool(c, k.GetBool(b))
	case KindInt, KindDurationMS:
		k.SetInt(c, k.GetInt(b))
	case KindFloat:
		k.SetFloat(c, k.GetFloat(b))
	case KindList:
		k.SetList(c, copyList(k.GetList(b)))
	}
}

// EnvOverride reports the environment variable that overrides this key, if set.
func (k Key) EnvOverride() (string, bool) {
	if k.Env == "" {
		return "", false
	}
	v, ok := os.LookupEnv(k.Env)
	return k.Env, ok && strings.TrimSpace(v) != ""
}

// FriendlyTable is the README table of friendly /set names.
func FriendlyTable() string {
	type row struct{ name, values, keys string }
	rows := []row{
		{"model", "main <name> | fast <name>|off | add <name> <endpoint> [id] | remove <name> | context <name> <tokens> | discover", "models, roles.main, roles.fast"},
		{"embed", "<url>|off", "roles.embed"},
		{"rerank", "<url>|off", "roles.rerank"},
		{"database", "<url>|off", "database.url"},
		{"theme", "amber | glacier | nebula | jade | rose | mono", "ui.theme"},
		{"appearance", "auto | dark | light", "ui.appearance"},
		{"welcome", "split | frame | minimal", "ui.welcome"},
		{"banner", "on | off", "ui.banner"},
		{"clear", "full | compact | none", "ui.clear_header"},
		{"pinned_header", "on | off", "ui.pinned_header"},
		{"emoji", "on | off", "ui.strip_emoji"},
		{"highlight", "on | off", "ui.code_highlight"},
		{"cursor", "on | off", "ui.cursor_color"},
		{"steps", "<n> | lookup|act|build <n>", "agent.max_steps.lookup, agent.max_steps.act, agent.max_steps.build"},
		{"budget", "<intent> <n>", "agent.explore_budget.*"},
		{"think", "on|off|auto | <intent> on|off|plan_step|until_plan | plan_think always|on_reject", "agent.think_mode, agent.think_answer, agent.think_lookup, agent.think_act, agent.build_thinking, agent.plan_think"},
		{"temperature", "<x> [intent]", "llm.temperature.answer, llm.temperature.lookup, llm.temperature.act, llm.temperature.build"},
		{"top_p", "<x>", "llm.top_p"},
		{"tool_choice", "named | required | auto", "llm.tool_choice_mode"},
		{"reasoning", "default | none | minimal | low | medium | high", "llm.reasoning_effort"},
		{"sticky_slots", "auto | on | off", "llm.sticky_slots"},
		{"sandbox", "auto | off", "safety.sandbox"},
		{"memory_limit", "<size> | auto", "safety.memory_limit"},
		{"approve", "ask | in_plan | all_safe", "agent.approve"},
		{"flow", "auto | try_first | plan_first", "agent.flow"},
		{"look", "auto | off", "agent.look"},
		{"team", "on | off", "agent.team"},
		{"team_runs", "1 | 2 | 3 | 4", "agent.team_runs"},
		{"plan", "act_low|act_high|build on|off", "agent.plan.act_low, agent.plan.act_high, agent.plan.build"},
		{"trace", "on | off", "ui.trace"},
		{"stats", "on | off", "ui.stats"},
		{"badge", "on | off", "ui.badge"},
		{"language", "auto | en | fr", "language.mode"},
		{"languages", "<list>", "language.languages"},
		{"web", "on|off | results <n> | search exa|searxng|off | searxng_url <url>|off | key", "tools.web.enabled, tools.web.results, tools.web.search, tools.web.searxng_url"},
		{"memory", "on | off", "memory.enabled"},
		{"rag", "on | off", "rag.enabled"},
		{"idle", "<minutes>", "memory.session_idle_minutes"},
		{"retention", "<days>", "memory.retention_days"},
		{"elide", "<trigger> <target>", "context.elide_trigger, context.elide_target"},
		{"ctx", "warn|hot <pct>", "ui.ctx_warn_pct, ui.ctx_hot_pct"},
		{"timeout", "shell <sec> | model <sec>", "tools.shell.default_timeout_sec, llm.idle_timeout_seconds"},
		{"mcp", "add stdio <name> <command> [args...] | add http <name> <url> | remove | enable | disable | trust <name> ask|read_only|auto | strangers <name> yes|no | allow | deny <name> <glob> | header | env <name> <KEY> <value>", "mcp.servers.*, mcp.max_inline_tools"},
		{"agents", "auto | on | off | max_per_turn <n> | token_budget <n> | model <name> | depth <n>", "agents.mode, agents.max_per_turn, agents.token_budget, agents.model, agents.depth"},
	}
	var b strings.Builder
	b.WriteString("| name | values | keys |\n| --- | --- | --- |\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "| %s | %s | %s |\n", r.name, r.values, r.keys)
	}
	return b.String()
}

// AgentsSubNames are the names `/set agents <name> <value>` takes, one per
// agents.* key besides agents.mode (which is `/set agents auto|on|off`).
var AgentsSubNames = []string{"max_per_turn", "token_budget", "model", "depth"}

// CompleteSet returns tab candidates for /set.
func CompleteSet(parts []string, partial string, haveSpace bool) []string {
	names := friendlyCompletions()
	if len(parts) <= 1 && !haveSpace {
		return filterPrefix(names, partial)
	}
	head := ""
	if len(parts) > 0 {
		head = parts[0]
	}
	switch head {
	case "default":
		return filterPrefix(append([]string{"all"}, friendlyTableNames()...), partial)
	case "theme":
		return filterPrefix(ThemeNames, partial)
	case "appearance":
		return filterPrefix([]string{"auto", "dark", "light"}, partial)
	case "welcome":
		return filterPrefix([]string{"split", "frame", "minimal"}, partial)
	case "approve":
		return filterPrefix([]string{"ask", "in_plan", "all_safe"}, partial)
	case "think":
		if len(parts) == 1 || (len(parts) == 2 && !haveSpace) {
			return filterPrefix([]string{"on", "off", "auto", "answer", "lookup", "act", "build", "plan_think"}, partial)
		}
		if len(parts) >= 2 && parts[1] == "plan_think" {
			return filterPrefix([]string{"always", "on_reject"}, partial)
		}
		return filterPrefix([]string{"on", "off", "auto", "plan_step", "until_plan"}, partial)
	case "model":
		if len(parts) == 1 || (len(parts) == 2 && !haveSpace) {
			return filterPrefix([]string{"main", "fast", "add", "remove", "context", "discover"}, partial)
		}
		return nil
	case "steps":
		if len(parts) == 1 || (len(parts) == 2 && !haveSpace) {
			return filterPrefix([]string{"lookup", "act", "build"}, partial)
		}
		return nil
	case "plan":
		if len(parts) == 1 || (len(parts) == 2 && !haveSpace) {
			return filterPrefix([]string{"act_low", "act_high", "build"}, partial)
		}
		return filterPrefix([]string{"on", "off"}, partial)
	case "timeout":
		if len(parts) == 1 || (len(parts) == 2 && !haveSpace) {
			return filterPrefix([]string{"shell", "model"}, partial)
		}
		return nil
	case "ctx":
		if len(parts) == 1 || (len(parts) == 2 && !haveSpace) {
			return filterPrefix([]string{"warn", "hot"}, partial)
		}
		return nil
	case "web":
		if len(parts) >= 2 && parts[1] == "search" && (len(parts) > 2 || haveSpace) {
			return filterPrefix([]string{SearchExa, SearchSearxng, SearchOff}, partial)
		}
		return filterPrefix([]string{"on", "off", "results", "search", "searxng_url", "key"}, partial)
	case "agents":
		if len(parts) == 1 || (len(parts) == 2 && !haveSpace) {
			return filterPrefix(append([]string{AgentsAuto, AgentsOn, AgentsOff, "default"}, AgentsSubNames...), partial)
		}
		return nil
	case "mcp":
		if len(parts) == 1 || (len(parts) == 2 && !haveSpace) {
			return filterPrefix([]string{"add", "remove", "enable", "disable", "trust", "allow", "deny", "header", "env"}, partial)
		}
		if len(parts) >= 2 {
			switch parts[1] {
			case "add":
				return filterPrefix([]string{"stdio", "http"}, partial)
			case "trust":
				return filterPrefix([]string{"ask", "read_only", "auto"}, partial)
			}
		}
		return nil
	default:
		if k, _, ok := MatchKey(head); ok {
			if len(k.Allowed) > 0 {
				return filterPrefix(k.Allowed, partial)
			}
			if k.Kind == KindBool {
				return filterPrefix([]string{"on", "off", "default"}, partial)
			}
		}
		return filterPrefix(names, partial)
	}
}

func friendlyTableNames() []string {
	var out []string
	for _, line := range strings.Split(FriendlyTable(), "\n") {
		if !strings.HasPrefix(line, "| ") || strings.HasPrefix(line, "| name") || strings.HasPrefix(line, "| ---") {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) < 2 {
			continue
		}
		name := strings.TrimSpace(f[1])
		if name != "" {
			out = append(out, name)
		}
	}
	return out
}

func friendlyCompletions() []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	add("default")
	for _, line := range strings.Split(FriendlyTable(), "\n") {
		if !strings.HasPrefix(line, "| ") || strings.HasPrefix(line, "| name") || strings.HasPrefix(line, "| ---") {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) > 1 {
			add(strings.TrimSpace(f[1]))
		}
	}
	for i := range keyTable {
		add(keyTable[i].Path)
		if keyTable[i].Name != "" {
			add(keyTable[i].Name)
		}
	}
	return out
}

func filterPrefix(items []string, partial string) []string {
	partial = strings.ToLower(partial)
	var out []string
	for _, s := range items {
		if partial == "" || strings.HasPrefix(strings.ToLower(s), partial) {
			out = append(out, s)
		}
	}
	return out
}
