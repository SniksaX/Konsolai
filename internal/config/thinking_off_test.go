package config

import "testing"

func TestThinkingOffPerProvider(t *testing.T) {
	for name, want := range map[string]string{
		"openai": "effort", "openrouter": "reasoning", "groq": "effort", "together": "reasoning",
		"mistral": "effort", "deepseek": "thinking", "gemini": "effort", "anthropic": "",
	} {
		p, ok := Provider(name)
		if !ok {
			t.Fatalf("no preset %s", name)
		}
		if got := (Model{Endpoint: p.Endpoint}).ThinkingOff(); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if len(ProviderNames()) != 8 {
		t.Error("a new preset needs a line here")
	}
	if got := (Model{Endpoint: "http://127.0.0.1:8080/v1", ThinkingMode: "enabled"}).ThinkingOff(); got != "thinking" {
		t.Errorf("unknown server with a thinking_mode: %q", got)
	}
	if got := (Model{Endpoint: "http://127.0.0.1:8080/v1"}).ThinkingOff(); got != "" {
		t.Errorf("unknown server: %q", got)
	}
}

func TestHeadroomOfAModelThatThinksByDefault(t *testing.T) {
	ds, _ := Provider("deepseek")
	c := Builtin()
	c.Models = map[string]Model{
		"ds": {Endpoint: ds.Endpoint}, "off": {Endpoint: ds.Endpoint, ThinkingMode: "disabled"},
		"none": {Endpoint: ds.Endpoint, ReasoningEffort: "none"}, "local": {Endpoint: "http://127.0.0.1:8080/v1"},
	}
	for name, want := range map[string]bool{"ds": true, "off": false, "none": false, "local": false} {
		if got := c.ReasoningHeadroomFor(name) > 0; got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}
