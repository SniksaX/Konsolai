package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/staging"
	"github.com/SniksaX/Konsolai/internal/testsupport/grow"
)

// stopLayer stands for a sandbox in which a loop runs into the limit.
type stopLayer struct{ emptyLayer }

func (stopLayer) Run(context.Context, sandbox.Command) (sandbox.Outcome, error) {
	return sandbox.Outcome{ExitCode: -1}, &limits.Stop{Used: 7 << 30, All: 7 << 30, Limit: 7 << 30}
}

type memoryShell struct {
	t    *testing.T
	dir  string
	tool *shellTool
	out  bytes.Buffer
}

func newMemoryShell(t *testing.T, g *limits.Group, box *staging.Box) *memoryShell {
	t.Helper()
	m := &memoryShell{t: t, dir: t.TempDir()}
	guard, err := safety.New(m.dir)
	if err != nil {
		t.Fatal(err)
	}
	tool, _ := NewRegistry(guard, &m.out, nil, nil, nil, Options{SessionID: t.Name(), Box: box, Scratch: NewScratch()}).Get("run_shell")
	m.tool = tool.(*shellTool)
	m.tool.limits = g
	return m
}

func (m *memoryShell) run(cmd, cwd string) (Result, error) {
	m.t.Helper()
	raw, _ := json.Marshal(map[string]string{"cmd": cmd, "cwd": cwd})
	a, err := m.tool.Prepare(string(raw))
	if err != nil {
		return Result{}, err
	}
	r, err := a.Run(context.Background())
	if err != nil {
		m.t.Fatal(err)
	}
	return r, nil
}

func TestMemoryLimitOnTheMachine(t *testing.T) {
	for _, systemd := range []bool{true, false} {
		t.Run(map[bool]string{true: "systemd", false: "processes"}[systemd], func(t *testing.T) {
			g := limits.New(limits.Options{Max: 80 << 20, NoSystemd: !systemd})
			if g.Systemd() != systemd {
				t.Skip("no systemd for the user here")
			}
			m := newMemoryShell(t, g, nil)
			grow.Copy(t, m.dir)
			r, err := m.run("echo early | tee made; GROW_MB=200 ./grow; echo after", "")
			if err != nil {
				t.Fatal(err)
			}
			if !r.IsError || r.ExitCode == nil || *r.ExitCode != stoppedCode || r.Meta != "stopped at 80 MB" ||
				!strings.HasPrefix(r.Output, "Stopped: this command used more than 80 MB of memory. The same code will do it again.") || !strings.HasSuffix(r.Output, "\nexit_code: 137\nearly\n") {
				t.Errorf("result %+v", r)
			}
			if !strings.Contains(m.out.String(), "Your computer was protected.") || !strings.HasPrefix(r.ErrorLine, "Stopped at 80 MB of memory after ") {
				t.Errorf("the user sees %q, %q", m.out.String(), r.ErrorLine)
			}
			if b, _ := os.ReadFile(filepath.Join(m.dir, "made")); string(b) != "early\n" {
				t.Errorf("what it wrote before: %q", b)
			}
			if r, err := m.run("echo fine; exit 3", ""); err != nil || r.Output != "exit_code: 3\nfine\n" {
				t.Errorf("the next command: %+v, %v", r, err)
			}
		})
	}
}

func TestTooLittleMemoryToStart(t *testing.T) {
	m := newMemoryShell(t, limits.New(limits.Options{NoSystemd: true, Reserve: 1 << 50}), nil)
	r, err := m.run("echo ran", "")
	if err != nil || !r.IsError || r.ExitCode != nil || !strings.HasPrefix(r.Output, "Not started: ") || !strings.Contains(m.out.String(), "Close some programs") {
		t.Errorf("%+v, %v, the user sees %q", r, err, m.out.String())
	}
}

// After two stops the same script waits for a change.
func TestThirdRunIsRefused(t *testing.T) {
	newBox := func() *staging.Box {
		return staging.New(staging.Options{Open: func() (sandbox.Layer, error) { return stopLayer{}, nil }})
	}
	m := newMemoryShell(t, nil, newBox())
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(m.dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runs := func(cmd, cwd string, want bool) {
		t.Helper()
		_, err := m.run(cmd, cwd)
		if (err == nil) != want {
			t.Fatalf("%q: ran %v, %v", cmd, err == nil, err)
		}
		if err != nil && !strings.Contains(err.Error(), "stopped twice because it used too much memory") {
			t.Fatal(err)
		}
	}
	write("a.ts", "1")
	runs("bun a.ts", "", true)
	runs("bun a.ts 2>&1 | tail -30", "", true)
	runs(`rm -f x && bun a.ts; echo "exit=$?"`, "", false)
	runs("bun b.ts", "", true) // another script
	write("lib.ts", "22")      // a file that it can use
	runs("bun a.ts", "", true)
	runs("bun a.ts", "", false) // the change allowed one more run

	// The scratch folder is not in the project: a command that writes the
	// script counts.
	runs("bun s.ts", "scratch", true)
	runs("bun s.ts", "scratch", true)
	runs("bun s.ts", "scratch", false)
	m.tool.box = staging.New(staging.Options{Open: func() (sandbox.Layer, error) { return &recordingLayer{}, nil }})
	runs("echo 1 > s.ts", "scratch", true)
	m.tool.box = newBox()
	runs("bun s.ts", "scratch", true)

	// Another session counts for itself.
	m.tool.session = t.Name() + " 2"
	runs("bun a.ts", "", true)
}
