package web

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
)

// TestAgentNameIsMasked: the free-text name on agent_started and agent_ended
// goes through maskLiveEvent like every other free-text frame field.
func TestAgentNameIsMasked(t *testing.T) {
	key := "sk-" + strings.Repeat("Q7", 20)
	name := "probe-" + key
	started, ok := maskLiveEvent(event.AgentStarted{Agent: "a1", Name: name}).(event.AgentStarted)
	if !ok || strings.Contains(started.Name, key) || started.Agent != "a1" {
		t.Fatalf("agent_started %+v", started)
	}
	ended, ok := maskLiveEvent(event.AgentEnded{Agent: "a1", Name: name}).(event.AgentEnded)
	if !ok || strings.Contains(ended.Name, key) || ended.Agent != "a1" {
		t.Fatalf("agent_ended %+v", ended)
	}
	// A plain name passes unchanged.
	plain, _ := maskLiveEvent(event.AgentStarted{Agent: "a2", Name: "config-loader"}).(event.AgentStarted)
	if plain.Name != "config-loader" {
		t.Fatalf("plain name %q", plain.Name)
	}
}

// A busy label is free text too: it can name a command.
func TestBusyLabelIsMasked(t *testing.T) {
	key := "sk-" + strings.Repeat("Q7", 20)
	got, ok := maskLiveEvent(event.Busy{ID: "b", Label: "running sh t.sh " + key, On: true}).(event.Busy)
	if !ok || strings.Contains(got.Label, key) || !strings.Contains(got.Label, "sh t.sh") || got.ID != "b" || !got.On {
		t.Errorf("busy %+v", got)
	}
}

// TestAgentEffortIsMasked: the effort on agent_started (v0.9.0) is free text
// on the frame, so it goes through maskLiveEvent too.
func TestAgentEffortIsMasked(t *testing.T) {
	key := "sk-" + strings.Repeat("Q7", 20)
	started, ok := maskLiveEvent(event.AgentStarted{Agent: "a1", Effort: key}).(event.AgentStarted)
	if !ok || strings.Contains(started.Effort, key) {
		t.Fatalf("agent_started %+v", started)
	}
	plain, _ := maskLiveEvent(event.AgentStarted{Agent: "a1", Effort: "max"}).(event.AgentStarted)
	if plain.Effort != "max" {
		t.Fatalf("plain effort %q", plain.Effort)
	}
}
