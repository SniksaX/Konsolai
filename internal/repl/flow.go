package repl

import (
	"context"
	"sync/atomic"

	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/ui"
)

const (
	wordAuto = "auto"
	wordTry  = "try first"
	wordPlan = "plan first"
)

// nextFlow says how the next turn that changes something will work. It reads
// what turn.Runner reads: agent.flow, agent.approve, safety.sandbox and the
// state of the sandbox engine. Requests that decide it by themselves, such as
// one for a document, still get their plan and say why.
type nextFlow struct {
	ctx  context.Context
	cfg  Config
	wake func()

	// status is the engine's answer, asked once the setting needs it.
	status atomic.Pointer[sandbox.Status]
	asked  bool
	// dir is the folder that bad belongs to: this project has no sandbox.
	dir string
	bad bool
}

func (f *nextFlow) word(cwd string) string {
	run := f.cfg.Runner
	if run == nil {
		return wordPlan
	}
	prof := run.Profile
	if run.Config != nil {
		if snap := run.Config.Snapshot(); snap.Name != "" {
			prof = snap
		}
	}
	if !prof.TryFirst() || prof.SandboxOff() || prof.Agent.Approve == "in_plan" || run.Sandbox == nil {
		return wordPlan
	}
	if !f.asked {
		f.asked = true
		go f.ask()
	}
	if st := f.status.Load(); st != nil && st.State != sandbox.Active {
		return wordPlan
	}
	if f.dir != cwd {
		f.dir, f.bad = cwd, run.Sandbox.CheckProject(repo.Root(cwd)) != nil
	}
	if f.bad {
		return wordPlan
	}
	if prof.Auto() {
		return wordAuto
	}
	return wordTry
}

// ask waits for the check of the machine, which must not hold up the box, and
// draws the box again. env.Sandbox runs that check and waits for its end when
// the program stops.
func (f *nextFlow) ask() {
	if env := f.cfg.Env; env != nil && env.Sandbox != nil {
		env.Sandbox.Wait(f.ctx)
		if f.ctx.Err() != nil {
			return
		}
	}
	st := f.cfg.Runner.Sandbox.Status(f.ctx)
	f.status.Store(&st)
	f.wake()
}

// boxWordOf is the word in the upper rule of the main prompt.
func boxWordOf(st *session, flow *nextFlow) string {
	st.mu.Lock()
	shell, cwd := st.shell, st.cwd
	st.mu.Unlock()
	if shell {
		return "shell"
	}
	if name, mode := commands.ActiveInputMode(); mode != nil {
		return clean(name)
	}
	if !ui.Look() {
		return ""
	}
	return flow.word(cwd)
}
