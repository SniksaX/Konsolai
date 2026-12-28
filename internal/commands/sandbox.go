package commands

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// SandboxInfo is what the frontends show about the shell sandbox. It joins the
// safety.sandbox setting with the engine's probe. A nil value shows nothing.
type SandboxInfo struct {
	engine sandbox.Engine
	off    func() bool
	// project is why this project folder has no sandbox, or nil.
	project func() error
	start   sync.Once
	done    chan struct{}
	known   atomic.Pointer[sandbox.Status]
}

// NewSandboxInfo wraps the process's engine. off reads the current setting;
// root is the project's folder.
func NewSandboxInfo(engine sandbox.Engine, root string, off func() bool) *SandboxInfo {
	return &SandboxInfo{engine: engine, off: off, done: make(chan struct{}),
		project: sync.OnceValue(func() error { return engine.CheckProject(root) })}
}

// probe starts the machine check once, in the background.
func (s *SandboxInfo) probe() {
	s.start.Do(func() {
		go func() {
			st := s.engine.Status(context.Background())
			if st.State == sandbox.Active {
				_ = s.project() // so that Label does not wait for it either
			}
			s.known.Store(&st)
			close(s.done)
		}()
	})
}

// Close waits for a check that is still running: it starts boxes and has a
// folder in the cache folder, and both must be gone when the program ends.
func (s *SandboxInfo) Close() {
	s.start.Do(func() { close(s.done) }) // no check starts after this
	<-s.done
}

// Label is "" while commands run in the sandbox, otherwise a short warning. It
// never waits: until the first probe has answered it is "".
func (s *SandboxInfo) Label() string {
	if s == nil {
		return ""
	}
	if s.off() {
		return sandboxOffLabel
	}
	s.probe()
	if st := s.known.Load(); st != nil {
		if st.State == sandbox.Active && s.project() != nil {
			return sandboxOffLabel
		}
		return st.Label()
	}
	return ""
}

// On says that commands run in the sandbox. Like Label it never waits: until the
// first probe has answered it is false.
func (s *SandboxInfo) On() bool {
	if s == nil || s.off() {
		return false
	}
	s.probe()
	st := s.known.Load()
	return st != nil && st.State == sandbox.Active && s.project() == nil
}

const sandboxOffLabel = "no sandbox"

// Wait returns the label once the probe has answered or ctx ends.
func (s *SandboxInfo) Wait(ctx context.Context) string {
	if s == nil || s.off() {
		return s.Label()
	}
	s.probe()
	select {
	case <-s.done:
	case <-ctx.Done():
	}
	return s.Label()
}

// Notice is the line a one-shot run prints before it starts, or "".
func (s *SandboxInfo) Notice(ctx context.Context) string {
	if s.Wait(ctx) == "" {
		return ""
	}
	return s.check(ctx).detail
}

// check is the /doctor row.
func (s *SandboxInfo) check(ctx context.Context) doctorCheck {
	c := doctorCheck{mark: "!", name: "sandbox"}
	if s.off() {
		c.detail, c.fix = sandboxOffLabel+": safety.sandbox is off", "/set sandbox auto"
		return c
	}
	s.Wait(ctx)
	st := s.known.Load()
	switch {
	case st == nil:
		c.detail = "the check did not finish"
	case st.State == sandbox.Active && s.project() != nil:
		c.detail = sandboxOffLabel + ": " + strings.TrimPrefix(s.project().Error(), "sandbox: ")
		c.fix = "start Konsolai in a project folder of its own"
	case st.State == sandbox.Active:
		c.mark, c.detail = "✓", "active ("+st.Method+")"
	case st.State == sandbox.Container:
		// A container usually blocks an inner sandbox, so there is no fix to give.
		c.detail = st.Label()
	default:
		c.detail, c.fix = st.Label()+": "+st.Reason, st.Fix
	}
	return c
}

// memoryLimitCheck is the /doctor row of the limit for all commands and apps.
func memoryLimitCheck(env *Env) doctorCheck {
	g := limits.Shared()
	g.SetMax(env.Profile.MemoryLimit())
	c := doctorCheck{mark: "!", name: "memory limit", detail: g.Describe()}
	if g.Systemd() {
		c.mark = "✓"
	}
	return c
}

var findLook = turn.FindLook

// lookCheck is the /doctor row of the look at a changed page. Without it a turn
// does the same work, so nothing here is an error.
func lookCheck(ctx context.Context, env *Env) doctorCheck {
	c := doctorCheck{mark: "!", name: "page look"}
	env.Sandbox.Wait(ctx)
	switch {
	case !env.Profile.Looks():
		c.detail, c.fix = "off: agent.look is off", "/set look auto"
	case !env.Profile.TryFirst():
		c.detail, c.fix = "off: agent.flow is plan_first, and only a turn that works first looks at its page", "/set flow auto"
	case !env.Sandbox.On():
		c.detail = "off: it needs the sandbox"
	default:
		tools, why := findLook(env.Profile)
		if why != "" {
			c.detail = "off: " + why
			break
		}
		c.mark, c.detail = "✓", "a turn that changes a page opens it in "+tools.Browser
		if main := env.Profile.Roles.Main; env.Profile.ReadsPictures(main) {
			c.detail += "; " + main + " gets the pictures"
		} else {
			c.detail += "; you get the pictures, the main model gets text"
		}
	}
	return c
}
