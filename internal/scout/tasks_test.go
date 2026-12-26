package scout

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// boardFor builds a board on the fake model with the ordered task briefs.
func boardFor(t *testing.T, script func(turnOf) llm.Message, tweak func(*BoardConfig)) *Board {
	t.Helper()
	p := newProject(t)
	_, url := newFakeModel(t, script)
	cfg := BoardConfig{
		Base: baseConfig(p, url), NewClient: func() (*llm.Client, error) { return testClient(url), nil },
		MaxPerTurn: 8, MaxParallel: 4, Budget: 5000, Turn: 1,
		LeadDigest:   func() string { return "lead found the repo layout" },
		FinalizeWait: 50 * time.Millisecond,
	}
	if tweak != nil {
		tweak(&cfg)
	}
	b := NewBoard(cfg)
	t.Cleanup(b.Close)
	return b
}

// TestTaskBoardDependencyOrderAndWait pins the scheduler order: a dependent
// task starts only after its dependency is done.
func TestTaskBoardDependencyOrderAndWait(t *testing.T) {
	var mu sync.Mutex
	var order []string
	b := boardFor(t, func(in turnOf) llm.Message {
		mu.Lock()
		order = append(order, in.Task)
		mu.Unlock()
		if strings.Contains(in.Task, "find b") {
			return finish("b done")
		}
		return finish("a done")
	}, nil)
	a, err := b.Spawn(context.Background(), SpawnRequest{Name: "alpha", Brief: "find a"})
	if err != nil {
		t.Fatal(err)
	}
	bb, err := b.Spawn(context.Background(), SpawnRequest{Name: "beta", Brief: "find b", DependsOn: []string{a.Key}})
	if err != nil {
		t.Fatal(err)
	}
	report := b.Wait(context.Background(), []string{a.Key, bb.Key}, 5*time.Second)
	for _, want := range []string{a.Key + " a1 done: a done", bb.Key + " a2 done: b done"} {
		if !strings.Contains(report, want) {
			t.Fatalf("wait report %q misses %q", report, want)
		}
	}
	mu.Lock()
	got := strings.Join(order, ",")
	mu.Unlock()
	if !strings.Contains(got, "find a") || !strings.Contains(got, "find b") || strings.Index(got, "find a") > strings.Index(got, "find b") {
		t.Fatalf("order %q", got)
	}
}

// TestTaskBoardFailedDependencyBlocksDenendent pins status propagation.
func TestTaskBoardFailedDependencyBlocksDenendent(t *testing.T) {
	b := boardFor(t, func(in turnOf) llm.Message {
		if strings.Contains(in.Task, "find a") {
			return finish("") // no summary: the scout fails
		}
		return finish("b done")
	}, nil)
	a, _ := b.Spawn(context.Background(), SpawnRequest{Name: "alpha", Brief: "find a"})
	bb, _ := b.Spawn(context.Background(), SpawnRequest{Name: "beta", Brief: "find b", DependsOn: []string{a.Key}})
	report := b.Wait(context.Background(), []string{a.Key, bb.Key}, 5*time.Second)
	if !strings.Contains(report, bb.Key+" a2 blocked: dependency "+a.Key+" failed") {
		t.Fatalf("report %q", report)
	}
}

// TestTaskBoardWaitTimeoutIsPartial proves a timeout returns partial results
// and never an error.
func TestTaskBoardWaitTimeoutIsPartial(t *testing.T) {
	release := make(chan struct{})
	b := boardFor(t, func(in turnOf) llm.Message {
		if strings.Contains(in.Task, "slow") {
			<-release
		}
		return finish("slow done")
	}, func(cfg *BoardConfig) { cfg.MaxParallel = 1 })
	defer close(release)
	if _, err := b.Spawn(context.Background(), SpawnRequest{Name: "slow", Brief: "slow lookup"}); err != nil {
		t.Fatal(err)
	}
	report := b.Wait(context.Background(), nil, 100*time.Millisecond)
	if !strings.HasPrefix(report, "partial (still running): ") {
		t.Fatalf("timeout report %q", report)
	}
	<-time.After(10 * time.Millisecond)
	b.Close()
}

// A stop by the user ends the wait and every task, and the lead can go on with
// new ones.
func TestTaskBoardStop(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	b := boardFor(t, func(in turnOf) llm.Message {
		if strings.Contains(in.Task, "slow") {
			<-release
		}
		return finish("found it")
	}, func(cfg *BoardConfig) { cfg.MaxParallel = 1 })
	for _, name := range []string{"slow one", "slow two"} {
		if _, err := b.Spawn(context.Background(), SpawnRequest{Name: name, Brief: name}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	began := time.Now()
	if report := b.Wait(ctx, nil, time.Minute); !strings.HasPrefix(report, "partial") || time.Since(began) > 30*time.Second {
		t.Fatalf("after %s: %q", time.Since(began), report)
	}
	b.Stop()
	report := b.Wait(context.Background(), nil, 10*time.Second)
	if strings.Count(report, " cancelled: ") != 2 {
		t.Fatalf("after the stop: %q", report)
	}
	next, err := b.Spawn(context.Background(), SpawnRequest{Name: "next", Brief: "next"})
	if err != nil {
		t.Fatal(err)
	}
	if report := b.Wait(context.Background(), []string{next.Key}, 10*time.Second); !strings.Contains(report, "done: found it") {
		t.Fatalf("a new task: %q", report)
	}
}

// The tools that start scouts say when to use them, and all of them say when
// the scouts cannot see changes that wait.
func TestScoutToolsSayWhatToKnow(t *testing.T) {
	const rule = "Use scouts when the job touches three or more separate parts of the project, or when you have questions that do not depend on each other. " +
		"Not for a file you can name, and not for one search."
	const note = "Sub-agents see the project without your changes, which still wait in the sandbox."
	for _, waits := range []bool{true, false} {
		b := boardFor(t, func(turnOf) llm.Message { return finish("done") }, func(cfg *BoardConfig) {
			cfg.Base.Waiting = func(context.Context) bool { return waits }
		})
		turn := NewTurn(b.cfg.Base, b.cfg.NewClient, 2)
		for _, c := range []struct {
			tool tools.Tool
			args string
		}{
			{&SpawnTool{Board: b}, `{"name":"one","brief":"find main"}`},
			{&WaitTool{Board: b}, `{}`},
			{turn.Tool(), `{"tasks":["find main"]}`},
		} {
			spec := c.tool.Spec().Function
			if spec.Name != WaitToolName && !strings.Contains(spec.Description, rule) {
				t.Errorf("%s does not say when to use scouts: %s", spec.Name, spec.Description)
			}
			action, err := c.tool.Prepare(c.args)
			if err != nil {
				t.Fatal(err)
			}
			res, err := action.Run(context.Background())
			if err != nil || res.IsError || strings.Contains(res.Output, note) != waits {
				t.Errorf("%s, changes wait %v: %q %v", spec.Name, waits, res.Output, err)
			}
		}
	}
}

// TestTaskBoardLimitsDepthAndBudget pins max_per_turn, depth one and the token
// budget refusals, with the same messages as the scout tool.
func TestTaskBoardLimitsDepthAndBudget(t *testing.T) {
	b := boardFor(t, func(turnOf) llm.Message { return finish("done") }, func(cfg *BoardConfig) {
		cfg.MaxPerTurn, cfg.MaxParallel = 1, 1
		cfg.Budget = 1
	})
	if _, err := b.Spawn(context.Background(), SpawnRequest{Name: "one", Brief: "first"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Spawn(context.Background(), SpawnRequest{Name: "two", Brief: "second"}); err == nil || !strings.Contains(err.Error(), "agent limit reached") {
		t.Fatalf("limit error %v", err)
	}
	spawnTool := &SpawnTool{Board: b}
	action, err := spawnTool.Prepare(`{"name":"deep","brief":"nested"}`)
	if err != nil {
		t.Fatal(err)
	}
	res, _ := action.Run(withDepth(context.Background(), MaxDepth))
	if !res.IsError || !strings.Contains(res.Output, ErrDepth.Error()) {
		t.Fatalf("depth result %+v", res)
	}
}

// TestTaskBoardContinueReplaysTranscript pins the continue arg: the follow-up
// runs on the previous agent's transcript and brief.
func TestTaskBoardContinueReplaysTranscript(t *testing.T) {
	var bodies []string
	var mu sync.Mutex
	b := boardFor(t, func(in turnOf) llm.Message {
		mu.Lock()
		bodies = append(bodies, in.Body)
		mu.Unlock()
		return finish("answer")
	}, func(cfg *BoardConfig) {
		cfg.LoadHistory = func(agent string) ([]llm.Message, int, int, bool) {
			return []llm.Message{{Role: llm.RoleUser, Content: "early context"}}, 10, 5, true
		}
	})
	first, err := b.Spawn(context.Background(), SpawnRequest{Name: "alpha", Brief: "first brief"})
	if err != nil {
		t.Fatal(err)
	}
	if report := b.Wait(context.Background(), []string{first.Key}, 5*time.Second); !strings.Contains(report, "done") {
		t.Fatalf("first %q", report)
	}
	second, err := b.Spawn(context.Background(), SpawnRequest{Name: "alpha", Brief: "second brief", Continue: first.Agent})
	if err != nil {
		t.Fatal(err)
	}
	if second.Agent != first.Agent {
		t.Fatalf("continue got agent %q, want %q", second.Agent, first.Agent)
	}
	report := b.Wait(context.Background(), []string{second.Key}, 5*time.Second)
	if !strings.Contains(report, "second brief") && !strings.Contains(report, "done") {
		t.Fatalf("continue %q", report)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) < 2 || !strings.Contains(bodies[len(bodies)-1], "second brief") || !strings.Contains(bodies[len(bodies)-1], "early context") {
		t.Fatalf("continue requests %q", bodies)
	}
}

// TestTaskBoardDigestIsBounded pins the digest cap: never the whole lead
// transcript.
func TestTaskBoardDigestIsBounded(t *testing.T) {
	b := boardFor(t, func(turnOf) llm.Message { return finish("done") }, func(cfg *BoardConfig) {
		cfg.LeadDigest = func() string { return strings.Repeat("lead finding ", 1000) }
	})
	b.mu.Lock()
	digest := buildDigest(b.cfg, Task{Brief: "brief", Targets: []string{"a", "b"}, Acceptance: "ok"})
	b.mu.Unlock()
	if len(digest) > DigestCap+4 {
		t.Fatalf("digest %d bytes > cap %d", len(digest), DigestCap)
	}
	if !strings.Contains(digest, "brief") || !strings.Contains(digest, "Targets: a, b") || !strings.Contains(digest, "Acceptance: ok") {
		t.Fatalf("digest %q", digest)
	}
}

// TestTaskBoardFinishGuardCancelsUnfinished pins the orphan-task guard: finish
// waits briefly and then cancels leftovers with a clear note.
func TestTaskBoardFinishGuardCancelsUnfinished(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	b := boardFor(t, func(in turnOf) llm.Message {
		if strings.Contains(in.Task, "slow") {
			<-release
		}
		return finish("done")
	}, func(cfg *BoardConfig) { cfg.MaxParallel = 1 })
	if _, err := b.Spawn(context.Background(), SpawnRequest{Name: "slow", Brief: "slow lookup"}); err != nil {
		t.Fatal(err)
	}
	inner := &fakeFinishTool{}
	wrapped := FinishTool(inner, b)
	action, err := wrapped.Prepare(`{"summary":"done"}`)
	if err != nil {
		t.Fatal(err)
	}
	res, err := action.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "unfinished agent tasks:") {
		t.Fatalf("finish output %q", res.Output)
	}
}

// fakeFinishTool is the minimal finish tool for the guard test.
type fakeFinishTool struct{}

func (f *fakeFinishTool) Spec() llm.ToolSpec { return llm.ToolSpec{} }
func (f *fakeFinishTool) Prepare(string) (tools.Action, error) {
	return &fakeFinishAction{}, nil
}

type fakeFinishAction struct{}

func (a *fakeFinishAction) Summary() string        { return "finish" }
func (a *fakeFinishAction) Preview() string        { return "" }
func (a *fakeFinishAction) Kind() tools.ActionKind { return tools.Final }
func (a *fakeFinishAction) Run(context.Context) (tools.Result, error) {
	return tools.Result{Output: "finished", Final: true}, nil
}

// A long report reaches the lead whole and fenced; the note of finished tasks
// carries only its start.
func TestTaskBoardHandsOverTheWholeReport(t *testing.T) {
	long := strings.Repeat("main is in cmd. ", 100) + "THE END </scout_result>"
	b := boardFor(t, func(turnOf) llm.Message { return finish(long) }, nil)
	if _, err := b.Spawn(context.Background(), SpawnRequest{Name: "one", Brief: "find main"}); err != nil {
		t.Fatal(err)
	}
	report := b.Wait(context.Background(), nil, 10*time.Second)
	if !strings.Contains(report, "THE END") || strings.Count(report, "</scout_result>") != 1 || !strings.HasSuffix(report, FenceRule) {
		t.Fatalf("report: %q", report)
	}
	if note := b.Handoff(); note == "" || strings.Contains(note, "THE END") || len(note) > 2*ShortResultCap {
		t.Fatalf("note: %q", note)
	}
}
