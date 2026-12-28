package commands

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/look"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// fakeEngine answers Status with st once ready is closed.
type fakeEngine struct {
	st    sandbox.Status
	ready chan struct{}
	calls int
	// project is the answer of CheckProject.
	project error
}

func newFakeEngine(st sandbox.Status) *fakeEngine {
	e := &fakeEngine{st: st, ready: make(chan struct{})}
	close(e.ready)
	return e
}

func (e *fakeEngine) Status(context.Context) sandbox.Status {
	e.calls++
	<-e.ready
	return e.st
}

func (e *fakeEngine) Open(context.Context, sandbox.Turn) (sandbox.Layer, error) {
	return nil, sandbox.ErrUnavailable
}

func (e *fakeEngine) CheckProject(string) error { return e.project }

func TestSandboxInfo(t *testing.T) {
	missing := sandbox.Status{State: sandbox.Unavailable, Reason: "bubblewrap is not installed", Fix: "install bubblewrap"}
	for name, c := range map[string]struct {
		st                               sandbox.Status
		off                              bool
		project                          error
		label, mark, detail, fix, notice string
	}{
		"active":    {st: sandbox.Status{State: sandbox.Active, Method: "overlay"}, mark: "✓", detail: "active (overlay)"},
		"missing":   {st: missing, label: "no sandbox", mark: "!", detail: "no sandbox: bubblewrap is not installed", fix: "install bubblewrap", notice: "no sandbox: bubblewrap is not installed"},
		"container": {st: sandbox.Status{State: sandbox.Container, Reason: "x", Fix: "install it"}, label: "container, no inner sandbox", mark: "!", detail: "container, no inner sandbox", notice: "container, no inner sandbox"},
		// A home folder used as a project has no sandbox on a machine that has one.
		"project":     {st: sandbox.Status{State: sandbox.Active, Method: "overlay"}, project: sandbox.ErrUnsafeProject, label: "no sandbox", mark: "!", detail: "no sandbox: this project folder cannot be sandboxed", fix: "start Konsolai in a project folder of its own", notice: "no sandbox: this project folder cannot be sandboxed"},
		"unsupported": {st: sandbox.Status{State: sandbox.Unsupported, Reason: "Linux only"}, label: "no sandbox", mark: "!", detail: "no sandbox: Linux only", notice: "no sandbox: Linux only"},
		"off":         {st: sandbox.Status{State: sandbox.Active}, off: true, label: "no sandbox", mark: "!", detail: "no sandbox: safety.sandbox is off", fix: "/set sandbox auto", notice: "no sandbox: safety.sandbox is off"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newFakeEngine(c.st)
			e.project = c.project
			s := NewSandboxInfo(e, "", func() bool { return c.off })
			if got := s.Wait(context.Background()); got != c.label || s.Label() != c.label {
				t.Errorf("label %q, then %q, want %q", got, s.Label(), c.label)
			}
			if on := s.On(); on != (c.label == "") {
				t.Errorf("on is %v with the label %q", on, c.label)
			}
			if got := s.Notice(context.Background()); got != c.notice {
				t.Errorf("notice %q, want %q", got, c.notice)
			}
			if got, want := s.check(context.Background()), (doctorCheck{c.mark, "sandbox", c.detail, c.fix}); got != want {
				t.Errorf("check %+v, want %+v", got, want)
			}
			if c.off && e.calls != 0 || !c.off && e.calls != 1 {
				t.Errorf("%d probes", e.calls)
			}
		})
	}
	var none *SandboxInfo
	if none.On() || none.Label() != "" || none.Wait(context.Background()) != "" || none.Notice(context.Background()) != "" {
		t.Error("a missing sandbox shows something")
	}
}

// TestSandboxLabelNeverWaits: the prompt and the welcome screen call it.
func TestSandboxLabelNeverWaits(t *testing.T) {
	e := &fakeEngine{st: sandbox.Status{State: sandbox.Unsupported}, ready: make(chan struct{})}
	s := NewSandboxInfo(e, "", func() bool { return false })
	got := make(chan string, 1)
	go func() {
		if s.On() {
			got <- "on"
		}
		got <- s.Label()
	}()
	select {
	case l := <-got:
		if l != "" {
			t.Fatalf("label %q before the probe answered", l)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Label waits for the probe")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if c := s.check(ctx); c.mark != "!" || c.detail != "the check did not finish" {
		t.Fatalf("check %+v", c)
	}
	close(e.ready)
	if l := s.Wait(context.Background()); l != "no sandbox" {
		t.Fatalf("label %q", l)
	}
}

// TestSandboxCloseWaitsForTheProbe: the probe works in the cache folder, so a
// program that ends before it leaves files behind.
func TestSandboxCloseWaitsForTheProbe(t *testing.T) {
	e := &fakeEngine{st: sandbox.Status{State: sandbox.Active}, ready: make(chan struct{})}
	s := NewSandboxInfo(e, "", func() bool { return false })
	s.Label()
	closed := make(chan struct{})
	go func() { s.Close(); close(closed) }()
	select {
	case <-closed:
		t.Fatal("Close did not wait for the probe")
	case <-time.After(50 * time.Millisecond):
	}
	close(e.ready)
	<-closed

	unused := newFakeEngine(sandbox.Status{State: sandbox.Active})
	s = NewSandboxInfo(unused, "", func() bool { return false })
	s.Close()
	if s.Label(); unused.calls != 0 {
		t.Fatal("a check started after Close")
	}
}

// TestDoctorAndStatusShowTheSandbox: /set sandbox changes both rows at once,
// because they read the config service.
func TestDoctorAndStatusShowTheSandbox(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("defaults: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := configsvc.New(configsvc.Options{Path: path})
	prof, err := svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	env := &Env{Out: &out, Err: &out, Plain: true, Profile: prof, ConfigSvc: svc, Cwd: t.TempDir()}
	run := func(name string, args ...string) string {
		out.Reset()
		Default().Dispatch(context.Background(), env, name, args)
		return out.String()
	}
	if s := run("doctor") + run("status"); strings.Contains(s, "sandbox") {
		t.Fatalf("a row without a sandbox to report:\n%s", s)
	}
	env.Sandbox = NewSandboxInfo(newFakeEngine(sandbox.Status{State: sandbox.Active, Method: "unshare"}), "", func() bool { return svc.Snapshot().SandboxOff() })
	for _, name := range []string{"doctor", "status"} {
		if s := run(name); !strings.Contains(s, "active (unshare)") {
			t.Errorf("%s:\n%s", name, s)
		}
	}
	run("set", "memory_limit", "4GB")
	for _, name := range []string{"doctor", "status"} {
		if s := run(name); !strings.Contains(s, "4.0 GB for all commands and apps together") {
			t.Errorf("%s after /set memory_limit 4GB:\n%s", name, s)
		}
	}
	for _, bad := range []string{"off", "100MB"} {
		if s := run("set", "memory_limit", bad); !strings.Contains(s, "safety.memory_limit must be") || svc.Snapshot().MemoryLimit() != 4<<30 {
			t.Errorf("/set memory_limit %s: %s", bad, s)
		}
	}
	run("set", "memory_limit", "auto")
	if svc.Snapshot().MemoryLimit() != 0 {
		t.Error("auto keeps the size")
	}
	run("set", "sandbox", "off")
	for _, name := range []string{"doctor", "status"} {
		if s := run(name); !strings.Contains(s, "no sandbox: safety.sandbox is off") {
			t.Errorf("%s after /set sandbox off:\n%s", name, s)
		}
	}
	if cfg, err := config.Load(path); err != nil {
		t.Fatal(err)
	} else if p, err := cfg.Resolve("default"); err != nil || !p.SandboxOff() {
		t.Fatalf("the file: %v %+v", err, p.Safety)
	}
	// The turn and these rows read the config service, which --session skips.
	run("set", "sandbox", "auto", "--session")
	if !svc.Snapshot().SandboxOff() {
		t.Fatal("--session now reaches the turn: update docs/configuration.md")
	}
}

// /doctor says why no turn looks at its page.
func TestDoctorPageLook(t *testing.T) {
	was := findLook
	t.Cleanup(func() { findLook = was })
	sees := true
	for name, c := range map[string]struct {
		look, flow  string
		state       sandbox.State
		why         string
		main        string
		mark        string
		detail, fix string
	}{
		"on":         {"auto", "auto", sandbox.Active, "", "sees", "✓", "a turn that changes a page opens it in /usr/bin/chromium; sees gets the pictures", ""},
		"text only":  {"auto", "try_first", sandbox.Active, "", "blind", "✓", "a turn that changes a page opens it in /usr/bin/chromium; you get the pictures, the main model gets text", ""},
		"off":        {"off", "auto", sandbox.Active, "", "sees", "!", "off: agent.look is off", "/set look auto"},
		"plan first": {"auto", "plan_first", sandbox.Active, "", "sees", "!", "off: agent.flow is plan_first, and only a turn that works first looks at its page", "/set flow auto"},
		"no sandbox": {"auto", "auto", sandbox.Container, "", "sees", "!", "off: it needs the sandbox", ""},
		"no browser": {"auto", "auto", sandbox.Active, "there is no Chromium: install chromium", "sees", "!", "off: there is no Chromium: install chromium", ""},
	} {
		t.Run(name, func(t *testing.T) {
			findLook = func(config.Config) (look.Tools, string) { return look.Tools{Browser: "/usr/bin/chromium"}, c.why }
			prof := config.Builtin()
			prof.Agent.Look, prof.Agent.Flow, prof.Roles.Main = c.look, c.flow, c.main
			prof.Models = map[string]config.Model{"sees": {Vision: &sees}, "blind": {}}
			env := &Env{Profile: prof, Sandbox: NewSandboxInfo(newFakeEngine(sandbox.Status{State: c.state}), "", func() bool { return false })}
			if got, want := lookCheck(context.Background(), env), (doctorCheck{c.mark, "page look", c.detail, c.fix}); got != want {
				t.Errorf("got  %+v\nwant %+v", got, want)
			}
		})
	}
}
