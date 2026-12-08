package turn

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestScratchDirRemovedAtTurnEnd: a turn's run_shell cwd "scratch" runs in a
// directory outside the project that is gone when the turn ends.
func TestScratchDirRemovedAtTurnEnd(t *testing.T) {
	var bodies []string
	calls := []llm.Message{
		shellCall("s1", "touch made.txt && pwd", "scratch"),
		matrixCall("f1", "finish", `{"summary":"done"}`),
	}
	r := testRunner(t, scriptModelBodies(t, calls, &bodies), autoConfirm{})
	project := t.TempDir()
	res := r.RunTurn(context.Background(), Request{Text: "smoke test the cli", Intent: "act", Cwd: project, New: true, Yes: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d (%s)", res.ExitCode, res.Reason)
	}
	dir := regexp.MustCompile(`/[^"\\]*konsolai-scratch-[0-9]+`).FindString(strings.Join(bodies, "\n"))
	if dir == "" {
		t.Fatal("the scratch command did not run in a scratch directory")
	}
	if strings.HasPrefix(dir, project) {
		t.Fatalf("scratch %q is inside the project", dir)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("scratch %q still exists after the turn: %v", dir, err)
	}
}
