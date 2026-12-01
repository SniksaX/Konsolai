package headless_test

import (
	"bytes"
	"context"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// sensitiveConfirmerAdapter asks the dedicated SensitiveWrite question through
// the scripted headless interactor. An approve-all answer for the plan must not
// skip it.
type sensitiveConfirmerAdapter struct {
	f *testsupport.ScriptedInteractor
}

func (a sensitiveConfirmerAdapter) Confirm(summary, preview string) (interaction.Decision, string, error) {
	ans, err := a.f.Ask(context.Background(), interaction.PlanApprovalQuestion(summary, preview))
	return ans.Decision(), "", err
}

func (a sensitiveConfirmerAdapter) ConfirmForced(summary, preview string) (interaction.Decision, string, error) {
	ans, err := a.f.Ask(context.Background(), interaction.OutsidePlanQuestion(summary, preview))
	return ans.Decision(), "", err
}

func (a sensitiveConfirmerAdapter) ConfirmSensitive(summary, preview string) (interaction.Decision, string, error) {
	ans, err := a.f.Ask(context.Background(), interaction.SensitiveWriteQuestion(summary, preview))
	return ans.Decision(), "", err
}

func headlessSensitiveRunner(t *testing.T, decision string, replies []llm.Message, answers []interaction.Answer, extra []string) (*turn.Runner, *bytes.Buffer, *testsupport.RecordingSink, *testsupport.ScriptedInteractor) {
	t.Helper()
	root := t.TempDir()
	client, _, endpoint := testsupport.NewProvider(t, decision, replies...)
	runtime := corestate.New(corestate.Options{})
	fake := testsupport.NewScriptedInteractor(answers...)
	sink := &testsupport.RecordingSink{}
	var out bytes.Buffer
	prof := headlessProfile(endpoint)
	prof.Safety.ExtraSensitivePaths = append([]string(nil), extra...)
	runner := &turn.Runner{
		Profile: prof,
		Client:  client,
		Mem:     memory.NewGuard(nil, nil),
		Out:     &out,
		Err:     &out,
		Sink:    sink,
		Runtime: runtime,
		Version: "headless",
		OpenConfirm: func(bool) (agent.Confirmer, func(), error) {
			return sensitiveConfirmerAdapter{fake}, func() {}, nil
		},
	}
	client.SetRuntime(runtime)
	runner.RebindNext = false
	t.Cleanup(func() { _ = root })
	return runner, &out, sink, fake
}

// TestHeadlessExtraSensitiveProfileReachesTheRegistry proves the profile glob
// reaches the tool registry through the turn: a write matched only by
// safety.extra_sensitive_paths asks the separate question, even after
// approve-all, and "n" leaves the file unwritten.
func TestHeadlessExtraSensitiveProfileReachesTheRegistry(t *testing.T) {
	root := t.TempDir()
	runner, _, sink, fake := headlessSensitiveRunner(t, decisionJSON("build", "low", false), []llm.Message{
		testsupport.PlanCall("write a deploy file", "deploy/run.txt"),
		testsupport.Assistant(testsupport.ToolCall("w1", "write_file", `{"path":"deploy/run.txt","content":"x"}`)),
		testsupport.FinishCall(),
	}, []interaction.Answer{
		{Choice: interaction.ChoiceApproveAll},
		{Choice: interaction.ChoiceReject},
	}, []string{"deploy/*.txt"})
	runner.Profile.Safety.ExtraSensitivePaths = []string{"deploy/*.txt"}
	res := runner.RunTurn(context.Background(), turn.Request{Text: "write a deploy file", Cwd: root})
	// The rejected code-running write is the turn's final refusal, so the
	// one-shot run exits with the dedicated refused code.
	if res.ExitCode != 6 {
		t.Fatalf("exit %d, want 6", res.ExitCode)
	}
	questions := fake.Questions()
	var sensitive interaction.Question
	found := false
	for _, q := range questions {
		if q.Kind == interaction.SensitiveWrite {
			sensitive, found = q, true
		}
	}
	if !found {
		t.Fatalf("no SensitiveWrite question in %v", questionKinds(questions))
	}
	if !strings.Contains(sensitive.Title, "runs code later") || !strings.Contains(sensitive.Title, "deploy/run.txt") {
		t.Fatalf("sensitive question title %q", sensitive.Title)
	}
	if _, err := os.Stat(filepath.Join(root, "deploy", "run.txt")); !os.IsNotExist(err) {
		t.Fatalf("rejected sensitive write exists (err=%v)", err)
	}
	finished := 0
	for _, e := range sink.Snapshot() {
		if f, ok := e.(event.ToolFinished); ok && !f.OK {
			finished++
		}
	}
	if finished == 0 {
		t.Fatal("recording sink saw no failed tool result for the rejected write")
	}
}

// TestHeadlessNeverWritableGitMetadataIsRefused proves the recording sink sees
// a tool refusal for a git metadata path, and the path stays untouched.
func TestHeadlessNeverWritableGitMetadataIsRefused(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	runner, _, sink, _ := headlessSensitiveRunner(t, decisionJSON("act", "low", false), []llm.Message{
		testsupport.Assistant(testsupport.ToolCall("w1", "write_file", `{"path":".git/config","content":"x"}`)),
		testsupport.FinishCall(),
	}, nil, nil)
	runner.RunTurn(context.Background(), turn.Request{Text: "write git config", Cwd: root})
	if _, err := os.Stat(filepath.Join(root, ".git", "config")); !os.IsNotExist(err) {
		t.Fatalf("git metadata write exists (err=%v)", err)
	}
	refused := false
	for _, e := range sink.Snapshot() {
		if r, ok := e.(event.ToolRejected); ok && strings.Contains(r.Reason, "git metadata") {
			refused = true
		}
	}
	if !refused {
		t.Fatal("recording sink saw no git metadata refusal")
	}
}

func questionKinds(qs []interaction.Question) []interaction.Kind {
	out := make([]interaction.Kind, len(qs))
	for i, q := range qs {
		out[i] = q.Kind
	}
	return out
}
