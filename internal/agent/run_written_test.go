package agent

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

type runWrittenConfirm struct {
	runDecision     interaction.Decision
	sensitiveReject bool
	runAsked        []string
	runPreviews     []string
}

func (c *runWrittenConfirm) Confirm(string, string) (interaction.Decision, string, error) {
	return interaction.Approve, "", nil
}

func (c *runWrittenConfirm) ConfirmForced(string, string) (interaction.Decision, string, error) {
	return interaction.Approve, "", nil
}

func (c *runWrittenConfirm) ConfirmSensitive(string, string) (interaction.Decision, string, error) {
	if c.sensitiveReject {
		return interaction.Reject, "", nil
	}
	return interaction.Approve, "", nil
}

func (c *runWrittenConfirm) ConfirmRunWritten(summary, preview string) (interaction.Decision, string, error) {
	c.runAsked = append(c.runAsked, summary)
	c.runPreviews = append(c.runPreviews, preview)
	switch c.runDecision {
	case interaction.Approve:
		return interaction.Approve, "", nil
	case interaction.Reject:
		return interaction.Reject, "", nil
	default:
		return interaction.Quit, "", nil
	}
}

func writeThenRunReplies(target, command string) []llm.Message {
	return []llm.Message{
		assistant(call("w1", "write_file", `{"path":"`+target+`","content":"echo hi"}`)),
		assistant(call("r1", "run_shell", `{"cmd":"`+command+`"}`)),
		assistant(call("f1", "finish", `{"summary":"done"}`)),
	}
}

func TestRunAfterWriteRefused(t *testing.T) {
	cases := []struct {
		name   string
		target string
		cmd    string
		file   string
	}{
		{"dot-slash", "scripts/run.sh", "./scripts/run.sh", "scripts/run.sh"},
		{"bash", "scripts/run.sh", "bash scripts/run.sh", "scripts/run.sh"},
		{"sh", "scripts/run.sh", "sh scripts/run.sh", "scripts/run.sh"},
		{"python", "scripts/run.py", "python scripts/run.py", "scripts/run.py"},
		{"node", "scripts/run.js", "node scripts/run.js", "scripts/run.js"},
		{"make", "Makefile", "make", "Makefile"},
		{"npm-run", "package.json", "npm run build", "package.json"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			conf := &runWrittenConfirm{runDecision: interaction.Reject}
			_, rep, err := setupCfg(t, writeThenRunReplies(tc.target, tc.cmd), conf, Config{MaxSteps: 5})
			if !errorsIsRefused(err) {
				t.Fatalf("err %v, want ErrRefused; tool output %q", err, rep.lastTool().Content)
			}
			if len(conf.runAsked) != 1 || !strings.Contains(conf.runAsked[0], tc.file) || !strings.Contains(conf.runAsked[0], "written earlier in this turn") {
				t.Fatalf("run question %q", conf.runAsked)
			}
			if !strings.Contains(rep.lastTool().Content, "rejected") {
				t.Fatalf("tool result %q", rep.lastTool().Content)
			}
		})
	}
}

func TestRunAfterWriteNeedsAUserEvenWithApproveAll(t *testing.T) {
	conf := &runWrittenConfirm{runDecision: interaction.Reject}
	_, _, err := setupCfg(t, []llm.Message{
		assistant(call("p1", "propose_plan", `{"summary":"write and run","steps":["write"],"files":["scripts/run.sh"],"commands":["bash scripts/run.sh"]}`)),
		assistant(call("w1", "write_file", `{"path":"scripts/run.sh","content":"echo hi"}`)),
		assistant(call("r1", "run_shell", `{"cmd":"bash scripts/run.sh"}`)),
		assistant(call("f1", "finish", `{"summary":"done"}`)),
	}, conf, Config{RequirePlan: true, MaxSteps: 6})
	if !errorsIsRefused(err) {
		t.Fatalf("err %v, want ErrRefused", err)
	}
	if len(conf.runAsked) != 1 {
		t.Fatalf("run question asked %d times", len(conf.runAsked))
	}
}

func TestRunAfterWriteApprovedByUserRuns(t *testing.T) {
	conf := &runWrittenConfirm{runDecision: interaction.Approve}
	_, rep, err := setupCfg(t, writeThenRunReplies("scripts/run.sh", "bash scripts/run.sh"), conf, Config{MaxSteps: 5})
	if err != nil {
		t.Fatalf("approved run failed: %v", err)
	}
	if len(conf.runAsked) != 1 {
		t.Fatalf("run question asked %d times", len(conf.runAsked))
	}
	if !strings.Contains(rep.lastTool().Content, "hi") {
		t.Fatalf("approved run output %q", rep.lastTool().Content)
	}
}

func TestCodeRunningWriteRefusedIsRefused(t *testing.T) {
	conf := &runWrittenConfirm{runDecision: interaction.Reject, sensitiveReject: true}
	_, _, err := setupCfg(t, []llm.Message{
		assistant(call("w1", "write_file", `{"path":"scripts/x.sh","content":"echo hi"}`)),
		assistant(call("f1", "finish", `{"summary":"done"}`)),
	}, conf, Config{MaxSteps: 4})
	if !errorsIsRefused(err) {
		t.Fatalf("err %v, want ErrRefused", err)
	}
}

func errorsIsRefused(err error) bool {
	return err != nil && strings.Contains(err.Error(), "refused")
}
