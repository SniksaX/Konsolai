package turn

import (
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

func connectingNotices(s *traceSink) (connecting, connected []string) {
	for _, e := range s.snapshot() {
		n, ok := e.(event.Notice)
		if !ok {
			continue
		}
		switch {
		case strings.HasPrefix(n.Text, "connecting "):
			connecting = append(connecting, n.Text)
		case strings.HasPrefix(n.Text, "connected "):
			connected = append(connected, n.Text)
		}
	}
	return connecting, connected
}

func warmScript() []llm.Message {
	return []llm.Message{
		{Role: llm.RoleAssistant, Content: routerSaysAct},
		matrixCall("c1", "billy__analytics_schema", `{}`),
		finishCall("done"),
	}
}

// TestSlowWarmUpPrintsOneConnectingLine: routing waits longer than the status
// delay for the named billy server, so one "connecting billy..." line is shown
// and a "connected billy" line replaces it when the server answers.
func TestSlowWarmUpPrintsOneConnectingLine(t *testing.T) {
	old := mcpStatusDelay
	mcpStatusDelay = 100 * time.Millisecond
	t.Cleanup(func() { mcpStatusDelay = old })
	p := &mcpProvider{script: warmScript()}
	r, _, _ := twoServerRunnerSlow(t, p, 2, 600*time.Millisecond)
	sink := &traceSink{}
	r.Sink = sink
	routedTurn(t, r, billyPrompt)
	connecting, connected := connectingNotices(sink)
	if len(connecting) != 1 || connecting[0] != "connecting billy..." {
		t.Fatalf("connecting lines %q, want one for billy", connecting)
	}
	if len(connected) != 1 || connected[0] != "connected billy" {
		t.Fatalf("connected lines %q, want one for billy", connected)
	}
}

// TestShortWarmUpPrintsNothing: a server that answers inside the status delay
// leaves no connecting line.
func TestShortWarmUpPrintsNothing(t *testing.T) {
	old := mcpStatusDelay
	mcpStatusDelay = 5 * time.Second
	t.Cleanup(func() { mcpStatusDelay = old })
	p := &mcpProvider{script: warmScript()}
	r, _, _ := twoServerRunnerSlow(t, p, 2, 50*time.Millisecond)
	sink := &traceSink{}
	r.Sink = sink
	routedTurn(t, r, billyPrompt)
	connecting, connected := connectingNotices(sink)
	if len(connecting) != 0 || len(connected) != 0 {
		t.Fatalf("lines for a short wait: %q %q", connecting, connected)
	}
}
