package agent

import (
	"os"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestFailedToolCarriesAnErrorReason: a failed tool that is not a shell (here
// outline on a missing file) still reports a short one-line reason on its
// tool_finished event, so the trace never shows ok=false with no error.
func TestFailedToolCarriesAnErrorReason(t *testing.T) {
	sink := &event.Recorder{}
	_, _, err := setupCfg(t, []llm.Message{
		assistant(call("outline-1", "outline", `{"path":"missing.go"}`)),
		assistant(call("finish-1", "finish", `{"summary":"done"}`)),
	}, nil, Config{Sink: sink, Now: newAgentClock().Now, Intent: "act"})
	if err != nil {
		t.Fatalf("agent run: %v", err)
	}
	found := false
	for _, e := range sink.Events() {
		finished, ok := e.(event.ToolFinished)
		if !ok || finished.ID != "outline-1" {
			continue
		}
		found = true
		if finished.OK {
			t.Fatalf("outline on a missing file finished ok: %+v", finished)
		}
		if strings.TrimSpace(finished.Error) == "" {
			t.Fatalf("failed outline has no error reason: %+v", finished)
		}
		if strings.Contains(finished.Error, "\n") || len([]rune(finished.Error)) > 200 {
			t.Fatalf("error reason is not one short line: %q", finished.Error)
		}
		if !strings.Contains(finished.Error, "missing.go") || strings.Contains(finished.Error, os.TempDir()) {
			t.Fatalf("error reason should name the file relative to the project: %q", finished.Error)
		}
	}
	if !found {
		t.Fatal("no tool_finished for the outline call")
	}
}
