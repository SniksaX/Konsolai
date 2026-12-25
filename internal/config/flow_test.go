package config

import "testing"

// The default flow tries first. A value in the file wins, and only that one
// counts as chosen by the user.
func TestFlowDefault(t *testing.T) {
	t.Setenv("KONSOLAI_PROFILE", "")
	const model = "defaults:\n  models:\n    default:\n      endpoint: http://localhost:8000/v1\n"
	for name, c := range map[string]struct {
		file     string
		flow     string
		try, set bool
	}{
		"no file":         {"", "try_first", true, false},
		"new config":      {model, "try_first", true, false},
		"plan first":      {model + "  agent:\n    flow: plan_first\n", "plan_first", false, true},
		"try first":       {model + "  agent:\n    flow: try_first\n", "try_first", true, true},
		"auto":            {model + "  agent:\n    flow: auto\n", "auto", true, true},
		"in the profile":  {model + "default_profile: work\nprofiles:\n  work:\n    agent:\n      flow: plan_first\n", "plan_first", false, true},
		"another setting": {model + "  agent:\n    approve: ask\n", "try_first", true, false},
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
			if got.Auto() != (c.flow == "auto") {
				t.Errorf("flow %q, auto %v", got.Agent.Flow, got.Auto())
			}
			if got.Agent.Flow != c.flow || got.TryFirst() != c.try || got.FlowSet() != c.set {
				t.Errorf("flow %q, try %v, set %v", got.Agent.Flow, got.TryFirst(), got.FlowSet())
			}
		})
	}
}
