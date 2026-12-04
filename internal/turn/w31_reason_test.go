package turn

// WEB-31: exit 5/4 turn-end reasons name the cause: the last failing check (with
// its exit code), the step limit, or a silent model stop.

import (
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/store"
)

func checkAction(seq int, cmd string, code int) store.ActionRow {
	return store.ActionRow{Seq: seq, Tool: "run_shell", Args: []byte(`{"cmd":"` + cmd + `"}`), ExitCode: &code}
}

func TestW31FailureReasons(t *testing.T) {
	workspace := "/tmp/w31/project"
	cases := []struct {
		name   string
		err    error
		checks []store.ActionRow
		want   string
	}{
		{"checks failed", agent.ErrRejected, []store.ActionRow{
			checkAction(1, "go test ./...", 0),
			checkAction(2, "cd /tmp/w31/project && bun test", 1),
		}, "checks failed: cd . && bun test (exit 1)"},
		{"step limit", agent.ErrMaxSteps, nil, "step limit reached (40 steps)"},
		{"model stopped", agent.ErrRejected, nil, "model stopped without finishing"},
		{"silent stop", agent.ErrNoAnswer, nil, "model stopped without finishing"},
	}
	for _, tc := range cases {
		got := failureReasonFor(tc.err, 40, tc.checks, workspace)
		if got != tc.want {
			t.Fatalf("%s: reason %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestW31DisplayCheckCommandShortensPaths(t *testing.T) {
	got := displayCheckCommand("cd /tmp/w31/project && bun test", "/tmp/w31/project")
	if got != "cd . && bun test" {
		t.Fatalf("command %q, want workspace shown as .", got)
	}
}
