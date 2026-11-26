package commands

import (
	"context"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/interaction/fake"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// frozenRunClock fixes the elapsed time of the executed-command line so the
// approval path can be recorded byte for byte.
func frozenRunClock(t *testing.T) {
	t.Helper()
	oldNow, oldElapsed := runNow, runElapsed
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	runNow = func() time.Time { return fixed }
	runElapsed = func(time.Time) time.Duration { return 42 * time.Millisecond }
	t.Cleanup(func() { runNow, runElapsed = oldNow, oldElapsed })
}

// TestRecordingB2Run pins the /run byte output with a frozen elapsed clock,
// including the approval and approve-all paths.
func TestRecordingB2Run(t *testing.T) {
	cases := []struct {
		name    string
		code    string
		port    func() *fake.Interactor
		wantOut string
		wantErr string
		want    int
	}{
		{
			name: "run-echo", code: "echo hi",
			wantOut: "echo hi\n    │ hi\n✓ exit 0 · 42ms\n",
		},
		{
			name: "run-approve-touch", code: "touch sample.txt",
			port: func() *fake.Interactor {
				return fake.New(interaction.Answer{Choice: interaction.ChoiceApprove})
			},
			wantOut: "touch sample.txt\n✓ exit 0 · 42ms\n",
		},
		{
			name: "run-approve-all-touch", code: "touch sample.txt",
			port: func() *fake.Interactor {
				return fake.New(interaction.Answer{Choice: interaction.ChoiceApproveAll})
			},
			wantOut: "touch sample.txt\n✓ exit 0 · 42ms\n",
		},
		{
			name: "run-failing", code: "exit 1",
			port: func() *fake.Interactor {
				return fake.New(interaction.Answer{Choice: interaction.ChoiceApprove})
			},
			wantOut: "exit 1\n✗ exit 1 · 42ms\n",
			want:    1,
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			env, out, errb := b2RecordingEnv(t)
			env.Cwd = t.TempDir()
			env.LoadHistory = func(context.Context, int) []histItem {
				return []histItem{{ID: "s1", Msgs: []llm.Message{{
					Role: llm.RoleAssistant, Content: "```bash\n" + c.code + "\n```\n",
				}}}}
			}
			if c.port != nil {
				env.Interactor = c.port()
			}
			frozenRunClock(t)
			code := runRun(context.Background(), env, nil)
			checkB2Recording(t, c.name, out.String(), errb.String(), code, c.want, c.wantOut, c.wantErr)
		})
	}
}
