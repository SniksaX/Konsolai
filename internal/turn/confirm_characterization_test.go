package turn

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
)

// charTurnConfirm is one scripted answer for the turn's confirmer seam.
type charTurnConfirm struct{ d interaction.Decision }

func (c charTurnConfirm) Confirm(string, string) (interaction.Decision, string, error) {
	return c.d, "", nil
}

func (c charTurnConfirm) ConfirmForced(string, string) (interaction.Decision, string, error) {
	return c.d, "", nil
}

type failTurnConfirm struct{ err error }

func (f failTurnConfirm) Confirm(string, string) (interaction.Decision, string, error) {
	return 0, "", f.err
}

func (f failTurnConfirm) ConfirmForced(string, string) (interaction.Decision, string, error) {
	return 0, "", f.err
}

// charTurnRunner builds a Runner whose confirmation seam is scripted and whose
// stderr is captured, so the exit-code mapping is pinned.
func charTurnRunner(t *testing.T, client *llm.Client, open func(bool) (agent.Confirmer, func(), error), stderr *bytes.Buffer) *Runner {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	return &Runner{
		Profile:     config.Profile{Name: "default", Memory: config.Memory{SessionIdleMinutes: 30}, Agent: config.Agent{BuildThinking: "plan_step"}},
		Client:      client,
		Mem:         memory.NewGuard(nil, nil),
		Out:         &bytes.Buffer{},
		Err:         stderr,
		OpenConfirm: open,
	}
}

func planReply() []llm.Message {
	return []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{
		ID:       "1",
		Type:     "function",
		Function: llm.FunctionCall{Name: "propose_plan", Arguments: `{"summary":"write a","steps":["write a.txt"],"files":["a.txt"]}`},
	}}}}
}

func TestIntegratorTurnConfirmGetsYesAndCloses(t *testing.T) {
	client := fakeLLM(t, []llm.Message{{Role: llm.RoleAssistant, Content: "hi"}})
	var stderr bytes.Buffer
	var gotYes bool
	closes := 0
	r := charTurnRunner(t, client, func(yes bool) (agent.Confirmer, func(), error) {
		gotYes = yes
		return charTurnConfirm{d: interaction.Approve}, func() { closes++ }, nil
	}, &stderr)
	res := r.RunTurn(context.Background(), Request{Text: "hello", Intent: "answer", Cwd: t.TempDir(), New: true, Yes: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d: %s", res.ExitCode, stderr.String())
	}
	if !gotYes {
		t.Fatal("OpenConfirm did not receive the --yes flag")
	}
	if closes != 1 {
		t.Fatalf("closer calls %d", closes)
	}
}

func TestIntegratorTurnConfirmQuitIsAborted(t *testing.T) {
	client := fakeLLM(t, planReply())
	var stderr bytes.Buffer
	r := charTurnRunner(t, client, func(bool) (agent.Confirmer, func(), error) {
		return charTurnConfirm{d: interaction.Quit}, func() {}, nil
	}, &stderr)
	res := r.RunTurn(context.Background(), Request{Text: "create a file", Intent: "build", Cwd: t.TempDir(), New: true})
	if res.ExitCode != 3 {
		t.Fatalf("want exit 3 for a quit at the prompt, got %d: %s", res.ExitCode, stderr.String())
	}
	if !strings.Contains(stderr.String(), "aborted") {
		t.Fatalf("stderr %q", stderr.String())
	}
}

func TestIntegratorTurnConfirmOpenErrorIsOne(t *testing.T) {
	client := fakeLLM(t, planReply())
	var stderr bytes.Buffer
	r := charTurnRunner(t, client, func(bool) (agent.Confirmer, func(), error) {
		return nil, func() {}, errors.New("no terminal")
	}, &stderr)
	res := r.RunTurn(context.Background(), Request{Text: "create a file", Intent: "build", Cwd: t.TempDir(), New: true})
	if res.ExitCode != 1 {
		t.Fatalf("want exit 1 when the confirmer cannot open, got %d", res.ExitCode)
	}
	if !strings.Contains(stderr.String(), "no terminal") {
		t.Fatalf("stderr %q", stderr.String())
	}
}

func TestIntegratorTurnConfirmReadErrorIsOne(t *testing.T) {
	client := fakeLLM(t, planReply())
	var stderr bytes.Buffer
	r := charTurnRunner(t, client, func(bool) (agent.Confirmer, func(), error) {
		return failTurnConfirm{err: errors.New("ui: read prompt: EOF")}, func() {}, nil
	}, &stderr)
	res := r.RunTurn(context.Background(), Request{Text: "create a file", Intent: "build", Cwd: t.TempDir(), New: true})
	if res.ExitCode != 1 {
		t.Fatalf("want exit 1 for a prompt read error, got %d", res.ExitCode)
	}
	if !strings.Contains(stderr.String(), "read prompt") {
		t.Fatalf("stderr %q", stderr.String())
	}
}
