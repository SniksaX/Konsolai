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
