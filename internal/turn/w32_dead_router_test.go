package turn

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// TestDeadRouterHostStopsBeforeTheAnswerCall pins B4: when the router call fails
// because its host is dead (connection refused), the turn must not run the
// answer call against the same dead host. Exactly one provider call sequence is
// attempted (the router's single immediate dead-host retry) and the turn ends
// with the cannot-reach reason.
func TestDeadRouterHostStopsBeforeTheAnswerCall(t *testing.T) {
	var buf bytes.Buffer
	logger, err := trace.Open(t.TempDir(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		logger.Close()
		trace.Install(nil)
	})

	const dead = "http://127.0.0.1:1/v1"
	client := llm.New(dead, "dead-model")
	// The page's status probe resolves the model/window before a turn, so the
	// answer client is not stopped by its own model resolution: without the B4
	// guard the answer call would run a second sequence against the same host.
	client.PinContext(128000)
	prof := config.Builtin()
	prof.Name = "w32-dead"
	prof.Models["dead"] = config.Model{Endpoint: dead, Model: "dead-model"}
	prof.Roles.Main = "dead"
	prof.Roles.Fast = ""
	prof.Roles.Embed = ""
	prof.Roles.Rerank = ""
	prof.Privacy.AllowRemote = false
	var errB bytes.Buffer
	r := testRunner(t, client, autoConfirm{})
	r.Profile = prof
	r.Mem = memory.NewGuard(nil, nil)
	r.Err = &errB

	res := r.RunTurn(context.Background(), Request{Text: "say hello", New: true, Cwd: t.TempDir()})
	if res.ExitCode != 1 {
		t.Fatalf("exit %d, want 1; stderr %q", res.ExitCode, errB.String())
	}
	if !strings.Contains(errB.String(), "cannot reach the model server") {
		t.Fatalf("stderr %q does not name the unreachable model server", errB.String())
	}
	starts := 0
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, " provider call start ") {
			starts++
		}
	}
	// One sequence: the router attempt plus its single immediate dead-host
	// retry. The old code added the answer sequence on the same dead host (4).
	if starts != 2 {
		t.Fatalf("%d provider call starts, want 2 (one dead-host sequence); trace:\n%s", starts, buf.String())
	}
}
