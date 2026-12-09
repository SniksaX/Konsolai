package scout

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// TestRunningScoutReportsLiveTokens: a scout that already made a model call
// and now waits on its second shows its tokens so far in Running(), not 0.
func TestRunningScoutReportsLiveTokens(t *testing.T) {
	p := newProject(t)
	f, url := newFakeModel(t, func(in turnOf) llm.Message {
		if len(in.Tools) == 0 {
			return toolCalls(call("r1", "list_dir", map[string]string{"path": "."}))
		}
		return finish("done")
	})
	entered := make(chan struct{}, 1)
	f.block = func(in turnOf) bool {
		if len(in.Tools) > 0 {
			select {
			case entered <- struct{}{}:
			default:
			}
			return true
		}
		return false
	}
	turn := newTestTurn(t, p, url, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan tools.Result, 1)
	go func() { done <- runTool(t, ctx, turn, "c1", "look around") }()
	defer func() {
		cancel()
		<-done
	}()
	<-entered
	running := turn.Running()
	if len(running) != 1 || running[0].TokensIn != 100 || running[0].TokensOut != 20 {
		t.Fatalf("running %+v, want 100 in / 20 out after the first call", running)
	}
}
