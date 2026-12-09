package turn

import (
	"context"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestRunnerConcurrentUse: turns on one runner, the REPL's shell output
// reader and the web's scout stop and listing run at the same time (run with
// -race). Turns on one runner are serialized; the readers never block a turn.
func TestRunnerConcurrentUse(t *testing.T) {
	calls := []llm.Message{
		shellCall("s1", "echo hi", ""),
		matrixCall("f1", "finish", `{"summary":"done"}`),
	}
	r := testRunner(t, scriptModel(t, calls), autoConfirm{})
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = r.RunTurn(context.Background(), Request{Text: "say hi", Intent: "act", Cwd: dir, New: true, Yes: true})
		}()
		go func() {
			defer wg.Done()
			for n := 0; n < 50; n++ {
				_, _ = r.ShellOutput(0)
				_ = r.StopScout("a1")
				_, _ = r.Scouts()
				_ = r.callTrace()
			}
		}()
	}
	wg.Wait()
}
