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
		name         string
		err          error
		checks       []store.ActionRow
		verification bool
		want         string
	}{
		{"rejected with last check", agent.ErrRejected, []store.ActionRow{
			checkAction(1, "go test ./...", 0),
			checkAction(2, "cd /tmp/w31/project && bun test", 1),
		}, false, "stopped: it went round in circles · last check failed: cd . && bun test (exit 1)"},
		{"rejected", agent.ErrRejected, nil, false, "stopped: it went round in circles"},
		{"step limit with last check", agent.ErrMaxSteps, []store.ActionRow{checkAction(1, "go test ./...", 1)}, false, "step limit reached (40 steps) · last check failed: go test ./... (exit 1)"},
		{"step limit", agent.ErrMaxSteps, nil, false, "step limit reached (40 steps)"},
		{"model stopped", agent.ErrRejected, nil, false, "stopped: it went round in circles"},
		{"silent stop with last check", agent.ErrNoAnswer, []store.ActionRow{checkAction(1, "go test ./...", 1)}, false, "model stopped without finishing · last check failed: go test ./... (exit 1)"},
		{"verification", nil, []store.ActionRow{checkAction(1, "go test ./...", 1)}, true, "checks failed: go test ./... (exit 1)"},
	}
	for _, tc := range cases {
		got := failureReasonFor(tc.err, 40, tc.checks, workspace, tc.verification)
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
