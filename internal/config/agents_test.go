package config

import (
	"strings"
	"testing"
)

func agentsProfile() Config {
	c := Builtin()
	c.Models = map[string]Model{
		"main":   {Endpoint: "https://203.0.113.5/v1", Model: "m"},
		"twin":   {Endpoint: "https://203.0.113.5/v1", Model: "small"},
		"other":  {Endpoint: "https://198.51.100.7/v1", Model: "o"},
		"local":  {Endpoint: "http://127.0.0.1:8000/v1"},
		"lan":    {Endpoint: "http://10.0.0.5:8000/v1"},
		"capped": {Endpoint: "http://127.0.0.1:9000/v1", MaxConcurrent: 7},
	}
	c.Roles.Main = "main"
	return c
}

func TestAgentsDefaults(t *testing.T) {
	c := Builtin()
	if c.AgentsMode() != AgentsAuto || (Config{}).AgentsMode() != AgentsAuto {
		t.Fatalf("default mode %q", c.AgentsMode())
	}
	if c.AgentsMaxPerTurn() != 4 || c.AgentsDepth() != 1 || c.AgentsTokenBudget() != 100000 {
		t.Fatalf("defaults: %d %d %d", c.AgentsMaxPerTurn(), c.AgentsDepth(), c.AgentsTokenBudget())
	}
	if c.AgentsModel() != c.Roles.Main {
		t.Fatalf("agents.model default %q, want the main role %q", c.AgentsModel(), c.Roles.Main)
	}
}

// A value in the user's file wins over the default. The older agents.enabled
// still counts, and agents.mode wins over it wherever it stands.
func TestAgentsModeInTheFile(t *testing.T) {
	t.Setenv("KONSOLAI_PROFILE", "")
	const model = "defaults:\n  models:\n    default:\n      endpoint: http://localhost:8000/v1\n"
	for name, c := range map[string]struct {
		file string
		want string
	}{
		"nothing set":      {model, "auto"},
		"another setting":  {model + "  agents:\n    max_per_turn: 2\n", "auto"},
		"mode on":          {model + "  agents:\n    mode: on\n", "on"},
		"mode off":         {model + "  agents:\n    mode: off\n", "off"},
		"mode auto":        {model + "  agents:\n    mode: auto\n", "auto"},
		"enabled":          {model + "  agents:\n    enabled: true\n", "on"},
		"not enabled":      {model + "  agents:\n    enabled: false\n", "off"},
		"mode, then old":   {model + "  agents:\n    mode: auto\n    enabled: false\n", "auto"},
		"old, then mode":   {model + "  agents:\n    enabled: true\n    mode: off\n", "off"},
		"old in a profile": {model + "default_profile: work\nprofiles:\n  work:\n    agents:\n      enabled: false\n", "off"},
		"mode and profile": {model + "  agents:\n    mode: on\ndefault_profile: work\nprofiles:\n  work:\n    agents:\n      enabled: false\n", "on"},
	} {
		t.Run(name, func(t *testing.T) {
			f, err := Parse([]byte(c.file), "test")
			if err != nil {
				t.Fatal(err)
			}
			got, err := f.Resolve("")
			if err != nil {
				t.Fatal(err)
			}
			if got.AgentsMode() != c.want {
				t.Errorf("mode %q, want %q", got.AgentsMode(), c.want)
			}
		})
	}
}

func TestAgentsModeRefusesOtherValues(t *testing.T) {
	for _, line := range []string{"mode: sometimes", "mode: true", "enabled: maybe"} {
		f, err := Parse([]byte("defaults:\n  agents:\n    "+line+"\n"), "test")
		if err == nil {
			_, err = f.Resolve("")
		}
		if err == nil || !strings.Contains(err.Error(), "agents.") {
			t.Errorf("%s: %v", line, err)
		}
	}
}

func TestMaxConcurrentFor(t *testing.T) {
	c := agentsProfile()
	for name, want := range map[string]int{"main": 20, "local": 3, "lan": 3, "capped": 7, "missing": 3} {
		if got := c.MaxConcurrentFor(name); got != want {
			t.Errorf("%s: %d, want %d", name, got, want)
		}
	}
}

func TestScoutModelHostRule(t *testing.T) {
	c := agentsProfile()
	for _, name := range []string{"", "main", "twin", "local", "lan"} {
		if err := c.ScoutModelError(name); err != nil {
			t.Errorf("%q refused: %v", name, err)
		}
	}
	err := c.ScoutModelError("other")
	if err == nil || !strings.Contains(err.Error(), "198.51.100.7") {
		t.Fatalf("a scout on another public host was allowed: %v", err)
	}
	if err := c.ScoutModelError("nope"); err == nil {
		t.Fatal("an unknown scout model was allowed")
	}
}

func TestValidateAgents(t *testing.T) {
	c := agentsProfile()
	if err := Validate(c); err != nil {
		t.Fatalf("valid profile: %v", err)
	}
	c.Agents.Depth = 2
	if err := Validate(c); err == nil || !strings.Contains(err.Error(), "agents.depth") {
		t.Fatalf("depth 2 accepted: %v", err)
	}
	c.Agents.Depth = 1
	c.Agents.Model = "other"
	if err := Validate(c); err == nil || !strings.Contains(err.Error(), "agents.model") {
		t.Fatalf("other public host accepted: %v", err)
	}
	c.Agents.Model = "lan"
	if err := Validate(c); err != nil {
		t.Fatalf("private host refused: %v", err)
	}
}

func TestMaxConcurrentRendersOnlyWhenSet(t *testing.T) {
	c := agentsProfile()
	out := renderShow(c)
	if strings.Count(out, "max_concurrent:") != 1 || !strings.Contains(out, "max_concurrent: 7") {
		t.Fatalf("max_concurrent rendering:\n%s", out)
	}
}
