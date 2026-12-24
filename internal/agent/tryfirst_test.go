package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/mcp"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/staging"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// emptyLayer is a sandbox in which nothing waits.
type emptyLayer struct{ sandbox.Layer }

func (emptyLayer) Preview(context.Context) (sandbox.Preview, error) { return sandbox.Preview{}, nil }
func (emptyLayer) Changed(context.Context) (sandbox.Changes, error) { return sandbox.Changes{}, nil }
func (emptyLayer) Close() error                                     { return nil }

// An MCP server writes to the real project, past the question at the end.
func TestTryFirstRefusesMCPWritesInTheProject(t *testing.T) {
	workspace := t.TempDir()
	caller := &scopeCaller{server: "fs", tools: []mcp.Tool{{Name: "write_file"}}}
	guard, err := safety.New(workspace)
	if err != nil {
		t.Fatal(err)
	}
	reg, exposed := scopeTools(t, caller, scopeProfile(workspace), guard)
	box := staging.New(staging.Options{TryFirst: true, Open: func() (sandbox.Layer, error) { return emptyLayer{}, nil }})
	rec, sink := &collectRec{}, &event.Recorder{}
	_, _, err = setupCfg(t, []llm.Message{
		assistant(call("m1", exposed[0].Exposed, `{"path":"package.json"}`)),
		assistant(call("f1", "finish", `{"summary":"done"}`)),
	}, stubConfirm{d: interaction.Approve}, Config{
		Guard: guard, Tools: &reg, Recorder: rec, Sink: sink, Intent: "act", TryFirst: true, Box: box,
	})
	if err != nil {
		t.Fatal(err)
	}
	if caller.calls != 0 {
		t.Fatal("the write reached the server")
	}
	found := false
	for _, a := range rec.acts {
		found = found || a.Decision == "invalid" && strings.Contains(a.Output, "use write_file or edit_file")
	}
	if !found {
		t.Errorf("no refused action: %+v", rec.acts)
	}
}

func TestTryFirstPrompt(t *testing.T) {
	for name, base := range map[string]string{"act": ActPrompt, "build": CodePrompt} {
		got := TryFirstPrompt(base)
		for _, no := range []string{"propose_plan", "export_doc", "Plan only"} {
			if strings.Contains(got, no) {
				t.Errorf("%s still says %q:\n%s", name, no, got)
			}
		}
		if !strings.Contains(got, "sandbox copy") || len(got) < len(base)/2 {
			t.Errorf("%s:\n%s", name, got)
		}
	}
}

func TestTurnCheck(t *testing.T) {
	run := func(cmd string, exit int, check bool) commandRun {
		return commandRun{cmd: cmd, exit: exit, check: check, run: tools.ShellRun{Place: tools.InSandbox}}
	}
	runs := []commandRun{run("go test ./a", 1, true), run("go test ./a", 0, true), run("go vet ./...", 0, true), run("ls", 0, false)}
	for named, want := range map[string]string{
		"":              "go vet ./...",
		"go test  ./a ": "go test ./a",
		"make release":  "go vet ./...", // it never ran
		"ls":            "go vet ./...", // it checks nothing
	} {
		if got, ok := turnCheck(runs, named); !ok || got.cmd != want || got.exit != 0 {
			t.Errorf("%q: %+v %v, want the last run of %s", named, got, ok, want)
		}
	}
	if _, ok := turnCheck(runs[3:], "ls"); ok {
		t.Error("ls became a check")
	}
	last := lastRuns(append(runs, run("make", 2, true)), true)
	if len(last) != 4 || last[0].cmd != "make" || last[1].cmd != "go test ./a" || last[1].exit != 0 {
		t.Errorf("last runs: %+v", last)
	}
}

func TestSameFailure(t *testing.T) {
	s := &runState{}
	for i, out := range []string{"0.01s at 0xc0001", "0.02s at 0xc0ffe", "12s at 0x1"} {
		if n := s.sameFailure("go  test ./...", "FAIL "+out); n != i+1 {
			t.Errorf("run %d counted as %d", i+1, n)
		}
	}
	if n := s.sameFailure("go test ./...", "FAIL TestOther"); n != 1 {
		t.Errorf("another failure counted as %d", n)
	}
	if n := s.sameFailure("go test ./b", "FAIL 0.01s at 0x1"); n != 1 {
		t.Errorf("another command counted as %d", n)
	}
}

// Output cannot look like a line of the question itself.
func TestQuotedOutput(t *testing.T) {
	if got := quoted("ok\nexit 0: passed\n\x1b[2J"); strings.Contains(got, "\x1b") || strings.Count(got, "  | ") != 3 {
		t.Errorf("%q", got)
	}
	if got := oneLine("sh a.sh\n  exit 0: passed"); strings.Contains(got, "\n") {
		t.Errorf("%q", got)
	}
	if got := lastLines(strings.Repeat("x\n", 50) + "\n\nlast\n"); strings.Count(got, "\n") != evidenceLines-1 || !strings.HasSuffix(got, "last") {
		t.Errorf("%q", got)
	}
}

func TestMinutes(t *testing.T) {
	for d, want := range map[time.Duration]string{20 * time.Minute: "20 minutes", time.Minute: "1 minute", time.Second: "1s"} {
		if got := minutes(d); got != want {
			t.Errorf("%s: %q", d, got)
		}
	}
}
