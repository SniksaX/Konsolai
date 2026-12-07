package web

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// TestToolRejectedIsTraced: a refused tool call writes one trace line with the
// tool name, the masked reason and the scout id, never its arguments.
func TestToolRejectedIsTraced(t *testing.T) {
	var buf lockedBuffer
	logger, err := trace.Open(t.TempDir(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		trace.Install(nil)
		logger.Close()
	})
	secret := "sk-" + strings.Repeat("Q7", 20)
	lt := &liveTurn{id: "turn-1"}
	sink := &webSink{turn: lt}
	sink.Emit(event.ToolRejected{Agent: "a1", ID: "c1", Tool: "run_shell", Args: "touch made.txt",
		Reason: "lookup can only run read-only commands; token " + secret})
	out := buf.String()
	if !strings.Contains(out, "tool rejected turn=turn-1 name=run_shell") || !strings.Contains(out, "agent=a1") ||
		!strings.Contains(out, "lookup can only run read-only commands") {
		t.Fatalf("no rejected trace line:\n%s", out)
	}
	if strings.Contains(out, secret) || strings.Contains(out, "made.txt") {
		t.Fatalf("the rejected trace line leaks the key or the arguments:\n%s", out)
	}
}
