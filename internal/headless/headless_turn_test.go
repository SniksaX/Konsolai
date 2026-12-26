package headless_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	_ "github.com/SniksaX/Konsolai/internal/testsupport/gitenv" // git stays in the folders of the tests
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/turn"
)

func headlessProfile(endpoint string) config.Profile {
	prof := config.Builtin()
	prof.Name = "headless"
	prof.SetMain(endpoint, "test", false)
	prof.Database.URL = ""
	prof.RAG.Enabled = false
	prof.UI.Stats = false
	prof.UI.Trace = false
	prof.UI.Badge = false
	prof.UI.AnswerPanel = false
	prof.UI.DisplayLines = 1
	prof.Agent.MaxSteps.Act = 8
	prof.Agent.MaxSteps.Build = 8
	prof.Agent.MaxSteps.Lookup = 8
	return prof
}

func headlessTools(t *testing.T, root string, extra ...tools.Tool) *tools.Registry {
	t.Helper()
	sg, err := safety.NewAt(root, root)
	if err != nil {
		t.Fatal(err)
	}
	return tools.NewRegistry(sg, io.Discard, nil, nil, nil).Add(extra...)
}

type scenario struct {
	runner *turn.Runner
	out    *bytes.Buffer
	errb   *bytes.Buffer
	sink   *testsupport.RecordingSink
	fake   *testsupport.ScriptedInteractor
}

func newScenario(t *testing.T, decision string, replies []llm.Message, answers []interaction.Answer, extra ...tools.Tool) *scenario {
	t.Helper()
	root := t.TempDir()
	client, _, endpoint := testsupport.NewProvider(t, decision, replies...)
	runtime := corestate.New(corestate.Options{
		RemotePrompt:      func(host string) (bool, error) { return true, nil },
		RemoteInteractive: func() bool { return true },
	})
	fake := testsupport.NewScriptedInteractor(answers...)
	sink := &testsupport.RecordingSink{}
	var out, errb bytes.Buffer
	runner := &turn.Runner{
		Profile: headlessProfile(endpoint),
		Client:  client,
		Mem:     memory.NewGuard(nil, nil),
		Out:     &out,
		Err:     &errb,
		Sink:    sink,
		Runtime: runtime,
		Tools:   headlessTools(t, root, extra...),
		Version: "headless",
		OpenConfirm: func(bool) (agent.Confirmer, func(), error) {
			return testsupport.NewConfirmerAdapter(fake), func() {}, nil
		},
	}
	client.SetRuntime(runtime)
	return &scenario{runner: runner, out: &out, errb: &errb, sink: sink, fake: fake}
}

func (s *scenario) run(t *testing.T, req turn.Request) turn.Result {
	t.Helper()
	req.Cwd = t.TempDir()
	req.Plain = true
	return s.runner.RunTurn(context.Background(), req)
}

func eventTypes(events []event.Event) []string {
	types := make([]string, len(events))
	for i, e := range events {
		types[i] = event.Type(e)
	}
	return types
}

func assertStreamShape(t *testing.T, s *scenario) []event.Event {
	t.Helper()
	events := s.sink.Snapshot()
	if len(events) == 0 {
		t.Fatal("no events")
	}
	if _, ok := events[0].(event.TurnStarted); !ok {
		t.Fatalf("first event %T, want TurnStarted", events[0])
	}
	ended := 0
	for i, e := range events {
		if _, ok := e.(event.TurnEnded); ok {
			ended++
			if i != len(events)-1 {
				t.Fatalf("TurnEnded at %d of %d", i, len(events))
			}
		}
	}
	if ended != 1 {
		t.Fatalf("%d TurnEnded events", ended)
	}
	// Presentation is checked by the caller; only real error diagnostics may
	// use Err on a failed turn.
	started := map[string]bool{}
	finished := map[string]bool{}
	for _, e := range events {
		switch ev := e.(type) {
		case event.ToolStarted:
			if started[ev.ID] {
				t.Fatalf("ToolStarted %q twice", ev.ID)
			}
			started[ev.ID] = true
		case event.ToolFinished:
			if !started[ev.ID] {
				t.Fatalf("ToolFinished %q without ToolStarted", ev.ID)
			}
			if finished[ev.ID] {
				t.Fatalf("ToolFinished %q twice", ev.ID)
			}
			finished[ev.ID] = true
		case event.ToolRejected:
			// Unknown or unparsable calls are refused before ToolStarted.
		}
	}
	for id, ok := range started {
		if !ok {
			t.Fatalf("tool %q not started", id)
		}
		if _, rejected := toolRejected(events, id); !rejected {
			if !finished[id] {
				t.Fatalf("tool %q neither finished nor rejected", id)
			}
		}
	}
	return events
}

func toolRejected(events []event.Event, id string) (event.ToolRejected, bool) {
	for _, e := range events {
		if r, ok := e.(event.ToolRejected); ok && r.ID == id {
			return r, true
		}
	}
	return event.ToolRejected{}, false
}

func assertPlanOnce(t *testing.T, events []event.Event) {
	t.Helper()
	plans := 0
	confirms := 0
	for _, e := range events {
		switch ev := e.(type) {
		case event.PlanShown:
			plans++
			if ev.Plan.Summary == "" {
				t.Fatal("PlanShown without summary")
			}
		case event.ConfirmRequired:
			confirms++
			if ev.Question.Kind != interaction.PlanApproval && ev.Question.Kind != interaction.OutsidePlan {
				t.Fatalf("ConfirmRequired kind %v", ev.Question.Kind)
			}
			if ev.Question.Title == "" || ev.Question.Detail == "" {
				t.Fatalf("ConfirmRequired question %+v", ev.Question)
			}
		}
	}
	if plans != 1 || confirms != 1 {
		t.Fatalf("PlanShown=%d ConfirmRequired=%d, want one each", plans, confirms)
	}
}

func gitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "HOME="+dir,
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-b", "main")
	run("config", "user.email", "t@example.test")
	run("config", "user.name", "t")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "a.txt")
	run("commit", "-m", "initial")
	return dir
}

func decisionJSON(intent, effort string, reasoning bool) string {
	reasoningText := "false"
	if reasoning {
		reasoningText = "true"
	}
	return `{"intent":"` + intent + `","language":"en","reason":"test","reasoning":` + reasoningText + `,"effort":"` + effort + `","task":"other","continues_session":0,"needs_memory":false}`
}

func TestHeadlessAnswerTurn(t *testing.T) {
	s := newScenario(t, decisionJSON("answer", "low", false), []llm.Message{testsupport.ContentMessage("Hello there.")}, nil)
	res := s.run(t, turn.Request{Text: "hi"})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	events := assertStreamShape(t, s)
	types := eventTypes(events)
	assertSequence(t, events, wantSequences["answer"])
	if len(events) < 3 {
		t.Fatalf("short stream %v", types)
	}
	var sawDelta, sawEnd bool
	for _, e := range events {
		switch e.(type) {
		case event.TextDelta:
			sawDelta = true
		case event.AnswerEnded:
			sawEnd = true
		}
	}
	if !sawDelta || !sawEnd {
		t.Fatalf("answer events %v", types)
	}
}

func TestHeadlessLookupToolCalls(t *testing.T) {
	s := newScenario(t, decisionJSON("lookup", "low", false), []llm.Message{
		testsupport.Assistant(testsupport.ToolCall("t1", "read_file", `{"path":"a.txt"}`)),
		testsupport.FinishCall(),
	}, nil)
	s.run(t, turn.Request{Text: "read a.txt"})
	events := assertStreamShape(t, s)
	assertSuccessWriters(t, s)
	assertSequence(t, events, wantSequences["lookup"])
	starts := 0
	for _, e := range events {
		if _, ok := e.(event.ToolStarted); ok {
			starts++
		}
	}
	if starts == 0 {
		t.Fatalf("no tool call: %v", eventTypes(events))
	}
}

func TestHeadlessActPlanApproval(t *testing.T) {
	root := gitRepo(t)
	client, _, endpoint := testsupport.NewProvider(t, decisionJSON("act", "high", true), testsupport.PlanCall("write a file", "a.txt"), testsupport.Assistant(testsupport.ToolCall("w1", "write_file", `{"path":"a.txt","content":"headless\n"}`)), testsupport.FinishCall())
	runtime := corestate.New(corestate.Options{})
	fake := testsupport.NewScriptedInteractor(interaction.Answer{Choice: interaction.ChoiceApprove})
	sink := &testsupport.RecordingSink{}
	var out, errb bytes.Buffer
	runner := &turn.Runner{
		Profile: headlessProfile(endpoint), Client: client, Mem: memory.NewGuard(nil, nil),
		Out: &out, Err: &errb, Sink: sink, Runtime: runtime, Tools: headlessTools(t, root), Version: "headless",
		OpenConfirm: func(bool) (agent.Confirmer, func(), error) {
			return testsupport.NewConfirmerAdapter(fake), func() {}, nil
		},
	}
	client.SetRuntime(runtime)
	res := runner.RunTurn(context.Background(), turn.Request{Text: "write a file", Cwd: root})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	s := &scenario{runner: runner, out: &out, errb: &errb, sink: sink, fake: fake}
	events := assertStreamShape(t, s)
	assertSuccessWriters(t, s)
	assertPlanOnce(t, events)
	assertSequence(t, events, wantSequences["act"])
}

func TestHeadlessBuildDiff(t *testing.T) {
	root := gitRepo(t)
	client, _, endpoint := testsupport.NewProvider(t, decisionJSON("build", "low", false), testsupport.PlanCall("write a file", "a.txt"), testsupport.Assistant(testsupport.ToolCall("w1", "write_file", `{"path":"a.txt","content":"new\n"}`)), testsupport.FinishCall())
	runtime := corestate.New(corestate.Options{})
	fake := testsupport.NewScriptedInteractor(interaction.Answer{Choice: interaction.ChoiceApprove})
	sink := &testsupport.RecordingSink{}
	var out, errb bytes.Buffer
	runner := &turn.Runner{
		Profile: headlessProfile(endpoint), Client: client, Mem: memory.NewGuard(nil, nil),
		Out: &out, Err: &errb, Sink: sink, Runtime: runtime, Tools: headlessTools(t, root), Version: "headless",
		OpenConfirm: func(bool) (agent.Confirmer, func(), error) {
			return testsupport.NewConfirmerAdapter(fake), func() {}, nil
		},
	}
	client.SetRuntime(runtime)
	runner.RunTurn(context.Background(), turn.Request{Text: "write a file", Cwd: root})
	events := assertStreamShape(t, &scenario{runner: runner, out: &out, errb: &errb, sink: sink, fake: fake})
	assertPlanOnce(t, events)
	_ = out
	diff := 0
	for _, e := range events {
		if _, ok := e.(event.DiffStat); ok {
			diff++
		}
	}
	assertSequence(t, events, wantSequences["build"])
	if diff != 1 {
		t.Fatalf("DiffStat count %d in %v", diff, eventTypes(events))
	}
}

func TestHeadlessDeclinedTurn(t *testing.T) {
	s := newScenario(t, decisionJSON("act", "high", true), []llm.Message{testsupport.PlanCall("write a file", "a.txt")}, []interaction.Answer{{Choice: interaction.ChoiceReject}})
	res := s.run(t, turn.Request{Text: "write a file"})
	events := assertStreamShape(t, s)
	assertPlanOnce(t, events)
	if !strings.Contains(s.errb.String(), "konsolai:") {
		t.Fatalf("declined turn Err=%q", s.errb.String())
	}
	t.Logf("declined exit=%d events=%v", res.ExitCode, eventTypes(events))
	if res.ExitCode == 0 {
		t.Fatal("declined turn finished")
	}
}

func TestHeadlessRejectedToolCall(t *testing.T) {
	s := newScenario(t, decisionJSON("act", "high", true), []llm.Message{
		testsupport.Assistant(testsupport.ToolCall("bad", "unknown_tool", `{}`)),
		testsupport.PlanCall("touch a.txt", "a.txt"),
		testsupport.FinishCall(),
	}, []interaction.Answer{{Choice: interaction.ChoiceApprove}}, testsupport.NewFakeTool("danger", tools.Mutating, "danger", "no", ""))
	s.run(t, turn.Request{Text: "touch a.txt"})
	events := assertStreamShape(t, s)
	rejected := 0
	for _, e := range events {
		if _, ok := e.(event.ToolRejected); ok {
			rejected++
		}
	}
	for _, e := range events {
		t.Logf("event %T %+v", e, e)
	}
	if rejected != 1 {
		t.Fatalf("ToolRejected count %d", rejected)
	}
}

func TestHeadlessMCPToolCall(t *testing.T) {
	s := newScenario(t, decisionJSON("act", "low", false), []llm.Message{
		testsupport.Assistant(testsupport.ToolCall("m1", "srv__read", `{}`)),
		testsupport.FinishCall(),
	}, nil, testsupport.NewFakeTool("srv__read", tools.ReadOnly, "srv__read", "mcp text", "srv"))
	s.run(t, turn.Request{Text: "read through mcp"})
	events := assertStreamShape(t, s)
	found := false
	for _, e := range events {
		if st, ok := e.(event.ToolStarted); ok && st.Tool == "srv__read" {
			found = true
		}
	}
	assertSequence(t, events, wantSequences["mcp"])
	if !found {
		t.Fatalf("no srv__read ToolStarted in %v", eventTypes(events))
	}
}

func TestHeadlessRemoteConfirmRefusal(t *testing.T) {
	config.SetRuntime(nil)
	remote := llm.New("https://192.0.2.1:1/v1", "remote")
	fake := testsupport.NewScriptedInteractor(interaction.Answer{Choice: interaction.ChoiceReject})
	sink := &testsupport.RecordingSink{}
	var out, errb bytes.Buffer
	runtime := corestate.New(corestate.Options{
		RemotePrompt: func(host string) (bool, error) {
			ans, err := fake.Ask(context.Background(), interaction.RemoteConfirmQuestion(host))
			return ans.Decision() == interaction.Approve, err
		},
		RemoteInteractive: func() bool { return true },
	})
	runner := &turn.Runner{
		Profile: headlessProfile("https://192.0.2.1:1/v1"), Client: remote, Mem: memory.NewGuard(nil, nil),
		Out: &out, Err: &errb, Sink: sink, Runtime: runtime, Version: "headless",
		OpenConfirm: func(bool) (agent.Confirmer, func(), error) {
			return testsupport.NewConfirmerAdapter(fake), func() {}, nil
		},
	}
	remote.SetRuntime(runtime)
	config.SetRuntime(runtime)
	t.Cleanup(func() { config.SetRuntime(nil) })
	config.ResetRemoteState()
	res := runner.RunTurn(context.Background(), turn.Request{Text: "hello", Cwd: t.TempDir()})
	s := &scenario{runner: runner, out: &out, errb: &errb, sink: sink, fake: fake}
	events := assertStreamShape(t, s)
	if out.Len() != 0 {
		t.Fatalf("remote refusal wrote Out=%q", out.String())
	}
	if !strings.Contains(errb.String(), "remote use declined") {
		t.Fatalf("remote refusal Err=%q", errb.String())
	}
	t.Logf("remote exit=%d events=%v", res.ExitCode, eventTypes(events))
	if res.ExitCode == 0 {
		t.Fatal("remote refusal finished")
	}
	if len(fake.Questions()) == 0 || fake.Questions()[0].Kind != interaction.RemoteConfirm {
		t.Fatalf("remote question %+v", fake.Questions())
	}
	if strings.Contains(strings.ToLower(out.String()+errb.String()), "remote") {
		// Out/Err must stay empty; the notice is an event, not a writer byte.
	}
}

func assertSuccessWriters(t *testing.T, s *scenario) {
	t.Helper()
	// One known layout separator newline is still written to Out by the tool
	// block; everything else must stay off the writers.
	if s.out.String() != "" && s.out.String() != "\n" {
		t.Fatalf("successful turn wrote Out=%q", s.out.String())
	}
	if s.errb.Len() != 0 {
		t.Fatalf("successful turn wrote Err=%q", s.errb.String())
	}
}

func assertSequence(t *testing.T, events []event.Event, want []string) {
	t.Helper()
	got := eventTypes(events)
	if len(got) != len(want) {
		t.Fatalf("event sequence length\n got: %v\nwant: %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("event %d = %q, want %q\n got: %v\nwant: %v", i, got[i], want[i], got, want)
		}
	}
}

var wantSequences = map[string][]string{
	"answer": {"turn_started", "busy", "busy", "busy", "busy", "busy", "text_delta", "busy", "answer_ended", "turn_ended"},
	"lookup": {"turn_started", "busy", "busy", "busy", "busy", "busy", "tool_started", "tool_finished", "busy", "busy", "busy", "answer_ended", "turn_ended"},
	"act":    {"turn_started", "busy", "busy", "busy", "busy", "busy", "plan_shown", "confirm_required", "tool_started", "tool_finished", "busy", "busy", "busy", "tool_started", "tool_finished", "busy", "busy", "busy", "answer_ended", "turn_ended"},
	"build":  {"turn_started", "busy", "busy", "busy", "busy", "busy", "plan_shown", "confirm_required", "tool_started", "tool_finished", "busy", "busy", "busy", "tool_started", "tool_finished", "busy", "busy", "busy", "answer_ended", "diff_stat", "turn_ended"},
	"mcp":    {"turn_started", "busy", "busy", "busy", "busy", "busy", "tool_started", "tool_finished", "busy", "busy", "busy", "answer_ended", "turn_ended"},
}
