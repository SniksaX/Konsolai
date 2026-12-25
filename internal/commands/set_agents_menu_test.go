package commands

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
)

// agentsSubKeys are the agents.* keys besides agents.mode, by the name the
// /set agents level uses for each.
var agentsSubKeys = map[string]string{
	"max_per_turn": "agents.max_per_turn",
	"token_budget": "agents.token_budget",
	"model":        "agents.model",
	"depth":        "agents.depth",
}

// TestSetMenuListsEveryAgentsKey: the interactive /set menu has an agents
// entry whose level reaches every agents.* key (auto/on/off for agents.mode),
// and tab completion offers the same names.
func TestSetMenuListsEveryAgentsKey(t *testing.T) {
	env := &Env{Profile: config.Builtin()}
	var agents *Choice
	for _, ch := range setTree(env) {
		if ch.Value == "agents" {
			ch := ch
			agents = &ch
		}
	}
	if agents == nil {
		t.Fatalf("/set menu has no agents entry: %v", choiceValues(setTree(env)))
	}
	level := choiceValues(agents.Children())
	for _, want := range []string{"auto", "on", "off", "max_per_turn", "token_budget", "model", "depth"} {
		if !slices.Contains(level, want) {
			t.Errorf("/set agents level %v misses %q", level, want)
		}
	}
	for _, ch := range agents.Children() {
		if path, ok := agentsSubKeys[ch.Value]; ok {
			if len(ch.Children()) != 1 || ch.Children()[0].FreeText == nil {
				t.Errorf("/set agents %s has no value field (%s)", ch.Value, path)
			}
		}
	}

	top := config.CompleteSet(nil, "ag", false)
	for _, want := range []string{"agents", "agents.mode", "agents.max_per_turn", "agents.token_budget", "agents.model", "agents.depth"} {
		if !slices.Contains(top, want) {
			t.Errorf("/set ag completes %v, misses %q", top, want)
		}
	}
	sub := config.CompleteSet([]string{"agents"}, "", true)
	for _, want := range []string{"auto", "on", "off", "max_per_turn", "token_budget", "model", "depth"} {
		if !slices.Contains(sub, want) {
			t.Errorf("/set agents <tab> completes %v, misses %q", sub, want)
		}
	}
}

// TestSetAgentsSubKeysWrite: the line the menu builds, /set agents <name>
// <value>, writes that agents.* key.
func TestSetAgentsSubKeysWrite(t *testing.T) {
	env, path := agentsPersistEnv(t)
	for _, args := range [][]string{{"agents", "max_per_turn", "2"}, {"agents", "token_budget", "15000"}} {
		if code := Default().Dispatch(context.Background(), env, "set", args); code != 0 {
			t.Fatalf("/set %s: exit %d: %s", strings.Join(args, " "), code, env.Err)
		}
	}
	if env.Profile.Agents.MaxPerTurn != 2 || env.Profile.Agents.TokenBudget != 15000 {
		t.Fatalf("profile agents %+v", env.Profile.Agents)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "max_per_turn: 2") || !strings.Contains(string(raw), "token_budget: 15000") {
		t.Fatalf("agents keys not written:\n%s", raw)
	}
}
