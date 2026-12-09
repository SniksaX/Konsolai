package turn

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

type refusedConfirm struct{ sensitiveReject bool }

func (refusedConfirm) Confirm(string, string) (interaction.Decision, string, error) {
	return interaction.Approve, "", nil
}
func (refusedConfirm) ConfirmForced(string, string) (interaction.Decision, string, error) {
	return interaction.Approve, "", nil
}
func (c refusedConfirm) ConfirmSensitive(string, string) (interaction.Decision, string, error) {
	if c.sensitiveReject {
		return interaction.Reject, "", nil
	}
	return interaction.Approve, "", nil
}
func (refusedConfirm) ConfirmRunWritten(string, string) (interaction.Decision, string, error) {
	return interaction.Reject, "", nil
}

func writeRunReplies() []llm.Message {
	return []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("w1", "write_file", `{"path":"scripts/run.sh","content":"echo hi"}`)}},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("r1", "run_shell", `{"cmd":"bash scripts/run.sh"}`)}},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("f1", "finish", `{"summary":"done"}`)}},
	}
}

func sensitiveReplies() []llm.Message {
	return []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("w1", "write_file", `{"path":"scripts/x.sh","content":"echo hi"}`)}},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("f1", "finish", `{"summary":"done"}`)}},
	}
}

func TestRunAfterWriteRefusedExitCode(t *testing.T) {
	client := fakeLLM(t, writeRunReplies())
	r := testRunner(t, client, refusedConfirm{})
	res := r.RunTurn(context.Background(), Request{Text: "write and run", Intent: "act", RouterEffort: "low", Cwd: t.TempDir(), New: true})
	if res.ExitCode != 6 {
		t.Fatalf("exit %d, want 6", res.ExitCode)
	}
}

func TestCodeRunningWriteRefusedExitCode(t *testing.T) {
	t.Run("yes refuses", func(t *testing.T) {
		r := testRunner(t, fakeLLM(t, sensitiveReplies()), refusedConfirm{})
		res := r.RunTurn(context.Background(), Request{Text: "write a script", Intent: "act", RouterEffort: "low", Yes: true, Cwd: t.TempDir(), New: true})
		if res.ExitCode != 6 {
			t.Fatalf("exit %d, want 6", res.ExitCode)
		}
	})
	t.Run("user no", func(t *testing.T) {
		r := testRunner(t, fakeLLM(t, sensitiveReplies()), refusedConfirm{sensitiveReject: true})
		res := r.RunTurn(context.Background(), Request{Text: "write a script", Intent: "act", RouterEffort: "low", Cwd: t.TempDir(), New: true})
		if res.ExitCode != 6 {
			t.Fatalf("exit %d, want 6", res.ExitCode)
		}
	})
}

func TestRunAfterWriteRefusedByYesExitCode(t *testing.T) {
	r := testRunner(t, fakeLLM(t, writeRunReplies()), refusedConfirm{})
	res := r.RunTurn(context.Background(), Request{Text: "write and run", Intent: "act", RouterEffort: "low", Yes: true, Cwd: t.TempDir(), New: true})
	if res.ExitCode != 6 {
		t.Fatalf("exit %d, want 6", res.ExitCode)
	}
}

var _ agent.Confirmer = refusedConfirm{}
