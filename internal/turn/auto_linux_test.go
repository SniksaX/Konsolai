package turn

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

const cardArgs = `{"title":"A to-do page","steps":[{"what":"Server","how":"Go"},{"what":"Page","how":"HTML"}],"why":"It is small.","needs_network":false}`

func showPlan(id string) llm.Message { return matrixCall(id, "show_plan", cardArgs) }

// newAutoTurn is a build in the flow auto. The project is new.
func newAutoTurn(t *testing.T, e sandbox.Engine) *boxTurn {
	t.Helper()
	b := newBoxTurn(t, e)
	b.flow, b.intent, b.text = "auto", "build", "build a to-do page"
	if err := os.Remove(filepath.Join(b.dir, "a.txt")); err != nil {
		t.Fatal(err)
	}
	b.write("README.md", "# To do\n", b.dir)
	b.write(".gitignore", "bin/\n", b.dir)
	return b
}

// plans answers the questions about a plan one after the other. The last answer
// repeats, and every other question gets a yes.
func (b *boxTurn) plans(answers ...interaction.Answer) {
	n := 0
	b.user.answer = func(q interaction.Question) interaction.Answer {
		if q.Kind != interaction.ShowPlan {
			return interaction.Answer{Choice: interaction.ChoiceApprove}
		}
		n++
		return answers[min(n, len(answers))-1]
	}
}

var (
	buildIt = interaction.Answer{Choice: interaction.ChoiceApprove}
	stopIt  = interaction.Answer{Choice: interaction.ChoiceReject}
)

// planRows are the stored calls of show_plan with their decisions.
func (b *boxTurn) planRows() (out []string) {
	b.t.Helper()
	rows, err := b.mem.ListActions(context.Background(), b.res.SessionID)
	if err != nil {
		b.t.Fatal(err)
	}
	for _, r := range rows {
		if r.Tool == "show_plan" {
			has(b.t, "the stored plan", string(r.Args), "A to-do page")
			out = append(out, r.Decision)
		}
	}
	return out
}

// The whole way in a new project: the plan is the first call, the work goes on
// in the sandbox, and the last question comes as always.
func TestAutoTurn(t *testing.T) {
	e := boxEngine(t)
	t.Run("build it", func(t *testing.T) {
		b := newAutoTurn(t, e)
		b.plans(buildIt)
		b.run(showPlan("p"), sh("s", "echo home > $HOME/x; cat README.md"), write("w", "index.html", "<p>hi\n"))
		if b.res.ExitCode != 0 || b.user.kinds() != "show_plan keep_files" {
			t.Fatalf("exit %d %s, asked %s", b.res.ExitCode, b.res.Reason, b.user.kinds())
		}
		b.want("index.html", "<p>hi\n")
		lacks(t, "the first request", b.bodies[0], `"write_file"`, `"propose_plan"`)
		has(t, "the first request", b.bodies[0], `"show_plan"`, "Otherwise start at once.")
		if got := b.user.asked[0].Plan.Because; got != interaction.BecauseNewProject {
			t.Errorf("because %q", got)
		}
		row := b.flowRow()
		if row["flow"] != "auto" || row["plans"] != 1.0 || row["plan"] != "approved" || row["outcome"] != "kept" {
			t.Errorf("flow row: %v", row)
		}
	})
	t.Run("a yes allows no network", func(t *testing.T) {
		b := newAutoTurn(t, e)
		b.user.answer = func(q interaction.Question) interaction.Answer {
			if q.Kind == interaction.ShowPlan {
				return buildIt
			}
			return interaction.Answer{Choice: interaction.ChoiceReject}
		}
		b.run(showPlan("p"), shNeeds("n", "touch net.txt", "network"), write("w", "index.html", "x\n"))
		if got := b.user.kinds(); got != "show_plan host_command keep_files" {
			t.Errorf("asked %s", got)
		}
		b.want("net.txt", "(none)")
		b.want("index.html", "(none)")
	})
	t.Run("change", func(t *testing.T) {
		b := newAutoTurn(t, e)
		b.plans(interaction.Answer{Choice: interaction.ChoiceChange, Text: "without a server"}, buildIt)
		b.run(showPlan("p"), showPlan("q"), write("w", "index.html", "x\n"))
		has(t, "the model's messages", b.model(), "without a server")
		b.want("index.html", "x\n")
		if row := b.flowRow(); row["plans"] != 2.0 || row["plan"] != "approved" || strings.Join(b.planRows(), " ") != "rejected approved" {
			t.Errorf("flow row %v, stored %v", row, b.planRows())
		}
	})
	t.Run("a project with source", func(t *testing.T) {
		b := newAutoTurn(t, e)
		b.write("main.go", "package main\n", b.dir)
		// Only a change ends the offer, not a test in the sandbox.
		b.run(sh("s", "true && echo tested"), write("w", "a.txt", "x\n"), sh("l", "ls"))
		has(t, "the first request", b.bodies[0], `"show_plan"`, `"write_file"`)
		has(t, "the request after a test", b.bodies[1], `"name":"show_plan"`)
		lacks(t, "the request after a change", b.bodies[2], `"name":"show_plan"`)
		if row := b.flowRow(); row["flow"] != "auto" || row["plans"] != nil || row["plan"] != nil {
			t.Errorf("flow row: %v", row)
		}
	})
	t.Run("an act turn", func(t *testing.T) {
		b := newAutoTurn(t, e)
		b.intent = "act"
		b.run(write("w", "a.txt", "x\n"))
		has(t, "the first request", b.bodies[0], `"show_plan"`, `"write_file"`)
	})
}

// Auto plans first exactly where try first does.
func TestAutoFallsBack(t *testing.T) {
	e := boxEngine(t)
	for name, set := range map[string]func(b *boxTurn){
		"no sandbox": func(b *boxTurn) { b.engine = noEngine{} },
		"--yes":      func(b *boxTurn) { b.yes = true },
		"in_plan":    func(b *boxTurn) { b.setup = func(r *Runner) { r.Profile.Agent.Approve = "in_plan" } },
		"off":        func(b *boxTurn) { b.setup = func(r *Runner) { r.Profile.Safety.Sandbox = "off" } },
	} {
		t.Run(name, func(t *testing.T) {
			b := newAutoTurn(t, e)
			set(b)
			b.run()
			lacks(t, "the first request", b.bodies[0], "show_plan")
			has(t, "the first request", b.bodies[0], `"propose_plan"`)
			if row := b.flowRow(); row["flow"] != "plan_first" {
				t.Errorf("flow row: %v", row)
			}
		})
	}
	t.Run("all questions are skipped", func(t *testing.T) {
		b := newAutoTurn(t, e)
		b.setup = func(r *Runner) { r.Profile.Agent.Approve = "all_safe" }
		b.plans(buildIt)
		b.run(showPlan("p"), write("w", "index.html", "x\n"))
		if got := b.user.kinds(); got != "show_plan keep_files" {
			t.Errorf("asked %s", got)
		}
	})
}

// A stop at the plan ends the turn. A message that says to go on asks about the
// same plan, and the model hears nothing before the answer.
func TestAutoStopAndGoOn(t *testing.T) {
	e := boxEngine(t)
	stopped := func(t *testing.T, b *boxTurn) {
		t.Helper()
		if b.res.ExitCode != 130 || b.res.Outcome != "stopped" || b.user.kinds() != "show_plan" || HasHeld(b.res.SessionID) {
			t.Fatalf("exit %d, outcome %s, asked %s", b.res.ExitCode, b.res.Outcome, b.user.kinds())
		}
	}
	t.Run("stored", func(t *testing.T) {
		b := newAutoTurn(t, e)
		stop := b.stoppable()
		b.user.answer = func(interaction.Question) interaction.Answer { stop(); return interaction.Answer{Cancelled: true} }
		b.run(showPlan("p"))
		stopped(t, b)
		if row := b.flowRow(); row["plan"] != "stopped" || row["outcome"] != "stopped" || row["plans"] != 1.0 {
			t.Errorf("flow row: %v", row)
		}
		b.plans(stopIt)
		b.again("continue")
		stopped(t, b)
		if len(b.bodies) != 0 {
			t.Errorf("%d requests before the answer", len(b.bodies))
		}
		b.plans(buildIt)
		b.again("go on", write("w", "index.html", "x\n"))
		if got := b.user.kinds(); got != "show_plan keep_files" || b.res.ExitCode != 0 {
			t.Fatalf("exit %d, asked %s", b.res.ExitCode, got)
		}
		p := b.user.asked[0].Plan
		if p.Because != interaction.BecausePlanBefore || p.Title != "A to-do page" || len(p.Steps) != 2 {
			t.Errorf("plan %+v", p)
		}
		has(t, "the first request", b.bodies[0], "build a to-do page", "The user agrees with this direction", `"write_file"`)
		b.want("index.html", "x\n")
		if got := strings.Join(b.planRows(), " "); got != "rejected rejected approved" {
			t.Errorf("stored %s", got)
		}
	})
	t.Run("after a yes no plan is forced", func(t *testing.T) {
		b := newAutoTurn(t, e)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		b.ctx = ctx
		b.events = &cancelOn{traceSink: b.sink, word: "looking now", cancel: cancel}
		b.plans(buildIt)
		b.run(showPlan("p"), sh("s", "echo looking now; sleep 30"))
		if b.res.ExitCode != 130 {
			t.Fatalf("exit %d", b.res.ExitCode)
		}
		b.events, b.request = nil, func(q *Request) { q.SessionID = b.res.SessionID }
		b.again("continue", write("w", "index.html", "x\n"))
		has(t, "the first request", b.bodies[0], `"write_file"`)
		if got := b.user.kinds(); got != "keep_files" {
			t.Errorf("asked %s", got)
		}
	})
	t.Run("without a history", func(t *testing.T) {
		b := newAutoTurn(t, e)
		var bodies []string
		b.plans(stopIt, stopIt, buildIt)
		r := testRunner(t, scriptModelBodies(t, []llm.Message{showPlan("p"), write("w", "index.html", "x\n"), finishWith("f", "")}, &bodies), b.user)
		r.Mem, r.Sandbox, r.Sink = memory.NewGuard(nil, nil), e, b.sink
		setFlow(t, &r.Profile, "auto")
		for i, text := range []string{b.text, "continue", "continue"} {
			b.user.asked = nil
			b.res = r.RunTurn(context.Background(), Request{Text: text, Intent: map[bool]string{true: "build"}[i == 0], Cwd: b.dir, New: true, KeepOpen: true})
			if i < 2 {
				stopped(t, b)
			}
			if i == 1 && len(bodies) != 1 {
				t.Errorf("%d requests before the answer", len(bodies))
			}
		}
		if b.res.ExitCode != 0 || b.user.kinds() != "show_plan keep_files" {
			t.Fatalf("exit %d %s, asked %s", b.res.ExitCode, b.res.Reason, b.user.kinds())
		}
		has(t, "the request after the answer", bodies[1], "build a to-do page", "The user agrees with this direction")
		b.want("index.html", "x\n")
	})
}

func TestTryFirstHasNoPlan(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.run(write("w", "a.txt", "two\n"))
	lacks(t, "the first request", b.bodies[0], "show_plan")
	if row := b.flowRow(); row["flow"] != "try_first" || row["plans"] != nil || row["plan"] != nil {
		t.Errorf("flow row: %v", row)
	}
}
