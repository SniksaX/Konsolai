package turn

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/session"
	_ "github.com/SniksaX/Konsolai/internal/testsupport/gitenv" // git stays in the folders of the tests
)

// addCode puts bytes of code into the project. The test model has a window of
// 32768 tokens, so 64 KiB is the most that auto leaves to it alone.
func addCode(t *testing.T, dir string, bytes int) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "big.go"), []byte(strings.Repeat("x", bytes)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitAdd(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

const wholeTree = "Auto: this project has more than 16,000 tokens of code"

func TestSubAgentModes(t *testing.T) {
	for name, c := range map[string]struct {
		mode, choice string // of the config, of the turn
		big, git     bool
		effort       string
		want         bool
	}{
		"off, big":              {mode: "off", big: true},
		"on, small":             {mode: "on", want: true},
		"on, small, git":        {mode: "on", git: true, want: true},
		"on, low effort":        {mode: "on", effort: EffortLow},
		"auto, small":           {mode: "auto"},
		"auto, small, git":      {mode: "auto", git: true},
		"auto, big":             {mode: "auto", big: true, want: true},
		"auto, big, git":        {mode: "auto", big: true, git: true, want: true},
		"auto, big, low effort": {mode: "auto", big: true, effort: EffortLow},
		"the default is auto":   {big: true, want: true},
		"the turn says on":      {mode: "off", choice: "on", want: true},
		"the turn says off":     {mode: "on", choice: "off", big: true},
		"the turn says auto":    {mode: "on", choice: "auto"},
	} {
		t.Run(name, func(t *testing.T) {
			var bodies []string
			client := scriptModelBodies(t, []llm.Message{matrixCall("end", "finish", `{"summary":"done"}`)}, &bodies)
			r := testRunner(t, client, &countConfirm{})
			r.Profile.Agents.Mode = c.mode
			r.Profile.LLM.StickySlots = "off" // no request besides the chat
			dir := t.TempDir()
			if c.big {
				addCode(t, dir, 70000)
			} else {
				addCode(t, dir, 60000)
			}
			if c.git {
				gitAdd(t, dir)
			}
			if res := r.RunTurn(context.Background(), Request{Text: "look around", Intent: "act", Cwd: dir, New: true, Yes: true, Effort: c.effort, SubAgents: c.choice}); res.ExitCode != 0 {
				t.Fatalf("exit %d", res.ExitCode)
			}
			if got := strings.Contains(bodies[0], scout.UseRule); got != c.want {
				t.Errorf("in the prompt %v", got)
			}
			if got := slices.Contains(toolNamesOf([]byte(bodies[0])), scout.SpawnToolName); got != c.want {
				t.Errorf("offered %v", got)
			}
			if got := r.Client.Concurrency() > 0; got != c.want && c.effort == "" {
				t.Errorf("limited requests %v", got)
			}
		})
	}
}

// The project is measured once for a session.
func TestSubAgentsKeepTheSize(t *testing.T) {
	var bodies []string
	client := scriptModelBodies(t, []llm.Message{matrixCall("end", "finish", `{"summary":"done"}`)}, &bodies)
	r := testRunner(t, client, &countConfirm{})
	r.Mem = memory.NewGuardService(session.NewMemory(session.MemoryOptions{}), nil)
	r.Profile.LLM.StickySlots = "off"
	dir := t.TempDir()
	run := func(id string) (string, bool) {
		t.Helper()
		res := r.RunTurn(context.Background(), Request{Text: "look around", Intent: "act", Cwd: dir, New: id == "", SessionID: id, Yes: true})
		if res.ExitCode != 0 {
			t.Fatalf("exit %d", res.ExitCode)
		}
		return res.SessionID, slices.Contains(toolNamesOf([]byte(bodies[len(bodies)-1])), scout.SpawnToolName)
	}
	first, offered := run("")
	if offered {
		t.Fatal("offered in an empty folder")
	}
	addCode(t, dir, 70000)
	if _, offered = run(first); offered {
		t.Error("the same session measured again")
	}
	second, offered := run("")
	if !offered {
		t.Error("a new session did not measure")
	}
	if err := os.Remove(filepath.Join(dir, "big.go")); err != nil {
		t.Fatal(err)
	}
	if _, offered = run(second); !offered {
		t.Error("the second session lost its sub-agents")
	}
}

type lockedLog struct {
	mu     sync.Mutex
	events []event.Event
}

func (l *lockedLog) Emit(e event.Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, e)
}

// WantsLiveEvents asks for the frames of the agents too.
func (l *lockedLog) WantsLiveEvents() bool { return true }

func (l *lockedLog) all() []event.Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.events)
}

// The frame of an agent, its call and the stored session say why it was there.
// The turn is a lookup that steps up, which changes nothing about that.
func TestWhySubAgents(t *testing.T) {
	for mode, want := range map[string]string{config.AgentsOn: "On", config.AgentsAuto: wholeTree} {
		client := scriptModelBodies(t, []llm.Message{
			shellCall("m", "touch new.txt", ""),
			matrixCall("s", "agent_spawn", `{"name":"one","brief":"find main"}`),
			matrixCall("w", "agent_wait", `{}`), // or the scout has this one, and the lead the next
			matrixCall("end", "finish", `{"summary":"done"}`),
		}, nil)
		r := testRunner(t, client, &countConfirm{})
		svc := session.NewMemory(session.MemoryOptions{})
		r.Mem = memory.NewGuardService(svc, nil)
		r.Profile.Roles.Main = "main"
		r.Profile.Models = map[string]config.Model{"main": {Endpoint: client.Endpoint(), Model: "test"}}
		r.Profile.Agents.Mode = mode
		r.Profile.LLM.StickySlots = "off"
		log := &lockedLog{}
		r.Sink = log
		dir := t.TempDir()
		addCode(t, dir, 70000)
		res := r.RunTurn(context.Background(), Request{Text: "look around", Intent: "lookup", Cwd: dir, New: true, Yes: true})
		var started, meta string
		for _, e := range log.all() {
			switch e := e.(type) {
			case event.AgentStarted:
				started = e.Why
			case event.ToolFinished:
				if e.Name == scout.SpawnToolName {
					meta = e.Meta
				}
			}
		}
		if started != want || meta != "a1 started ("+want+")" {
			t.Errorf("%s: frame %q, call %q (exit %d)", mode, started, meta, res.ExitCode)
		}
		runs, err := svc.ListAgentRuns(context.Background(), res.SessionID)
		acts, aerr := svc.ListActions(context.Background(), res.SessionID)
		if err != nil || aerr != nil || len(runs) != 1 {
			t.Fatalf("%s: runs %+v %v %v", mode, runs, err, aerr)
		}
		if whys := AgentWhys(runs, acts); whys[0] != want {
			t.Errorf("%s: stored %q", mode, whys[0])
		}
	}
}
