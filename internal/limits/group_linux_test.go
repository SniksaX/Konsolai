package limits

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/SniksaX/Konsolai/internal/testsupport/grow"
)

// ways runs a test with both ways.
func ways(t *testing.T, max int64, test func(*testing.T, *Group)) {
	for _, systemd := range []bool{true, false} {
		t.Run(map[bool]string{true: "systemd", false: "processes"}[systemd], func(t *testing.T) {
			g := New(Options{Max: max, NoSystemd: !systemd})
			if g.Systemd() != systemd {
				t.Skip("no systemd for the user here: " + g.why)
			}
			if g.cg != nil {
				t.Cleanup(g.cg.close)
			}
			test(t, g)
		})
	}
}

func command(line string, env ...string) *exec.Cmd {
	cmd := exec.Command("bash", "-c", line)
	cmd.Env = append(os.Environ(), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

func self(t *testing.T) string { return "'" + grow.Program(t) + "'" }

func start(t *testing.T, g *Group, cmd *exec.Cmd) *Job {
	t.Helper()
	j, err := g.Start(cmd, Host)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Kill(-j.pid, unix.SIGKILL) })
	return j
}

func TestEndlessLoopIsStopped(t *testing.T) {
	ways(t, 80<<20, func(t *testing.T, g *Group) {
		// It runs below a shell, in a session of its own.
		cmd := command("setsid -w "+self(t)+"; echo after", "GROW_MB=200")
		var out bytes.Buffer
		cmd.Stdout = &out
		j := start(t, g, cmd)
		_ = cmd.Wait()
		dir := j.dir
		kills := cgroupNumber(filepath.Join(dir, "memory.events"), "oom_kill")
		stop := j.End()
		if stop == nil || stop.Limit != 80<<20 || stop.Used < 60<<20 || stop.Used > 110<<20 {
			t.Fatalf("stop %+v, output %q", stop, out.String())
		}
		if out.Len() > 0 {
			t.Errorf("a part of the command went on: %q", out.String())
		}
		if dir != "" && (kills != 0 || cgroupNumber(filepath.Join(g.cg.run, "memory.events"), "oom_kill") != 0) {
			t.Error("the kernel killed it, not Konsolai")
		}
		if ws := cmd.ProcessState.Sys().(syscall.WaitStatus); ws.Signal() != syscall.SIGKILL {
			t.Errorf("ended with %v", cmd.ProcessState)
		}
	})
}

// The larger one is stopped, and the other goes on.
func TestTwoShareTheLimit(t *testing.T) {
	ways(t, 100<<20, func(t *testing.T, g *Group) {
		small := command("exec "+self(t), "GROW_MB=40", "GROW_HOLD=1")
		out, err := small.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		first := start(t, g, small)
		if _, err := io.ReadFull(out, make([]byte, len(grow.Full))); err != nil {
			t.Fatal(err)
		}
		large := command("exec "+self(t), "GROW_MB=90", "GROW_HOLD=1") // alone it would fit
		second := start(t, g, large)
		_ = large.Wait()
		stop := second.End()
		if stop == nil || !stop.shared() || stop.Used >= 100<<20 { // a late look finds it full, but below the limit
			t.Fatalf("stop %+v", stop)
		}
		if first.stop != nil || unix.Kill(first.pid, 0) != nil {
			t.Error("the other command was stopped too")
		}
		_ = small.Process.Kill()
		_ = small.Wait()
		if stop := first.End(); stop != nil {
			t.Errorf("a kill by somebody else counts as the limit: %+v", stop)
		}
	})
}

func TestCommandsBehaveAsBefore(t *testing.T) {
	ways(t, 0, func(t *testing.T, g *Group) {
		run := func(line string, tune func(*exec.Cmd)) (string, int) {
			t.Helper()
			cmd := command(line)
			var out bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &out
			if tune != nil {
				tune(cmd)
			}
			j := start(t, g, cmd)
			_ = cmd.Wait()
			if stop := j.End(); stop != nil {
				t.Errorf("%s: %v", line, stop)
			}
			return out.String(), cmd.ProcessState.ExitCode()
		}
		for line, want := range map[string]int{"true": 0, "exit 7": 7, "kill -TERM $$": -1, "nosuchprogram": 127} {
			if _, got := run(line, nil); got != want {
				t.Errorf("%s: exit %d", line, got)
			}
		}
		plain, err := command("env | sort").Output()
		if got, _ := run("env | sort", nil); err != nil || got != string(plain) {
			t.Errorf("the environment differs: %q, %q", got, plain)
		}
		if got, _ := run("cat", func(c *exec.Cmd) { c.Stdin = strings.NewReader("typed") }); got != "typed" {
			t.Errorf("stdin: %q", got)
		}
		if got, _ := run("cat /proc/$$/oom_score_adj /proc/self/oom_score_adj; ps -o pgid= $$; echo $$", nil); !strings.HasSuffix(got, strconv.Itoa(oomScore)+"\n"+field(got, 2)+"\n"+field(got, 3)+"\n") || field(got, 2) != field(got, 3) {
			t.Errorf("score or process group: %q", got)
		}
		if _, err := g.Start(exec.Command("/nosuchprogram"), Host); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("a program that is not there: %v", err)
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.forget(); len(g.jobs) != 0 {
			t.Errorf("%d jobs left", len(g.jobs))
		}
	})
}

func field(s string, i int) string {
	if f := strings.Fields(s); i < len(f) {
		return f[i]
	}
	return ""
}

// A process that detached itself still counts, and can be stopped.
func TestDetachedProcessCounts(t *testing.T) {
	ways(t, 60<<20, func(t *testing.T, g *Group) {
		cmd := command("setsid "+self(t)+" > /dev/null 2>&1 & sleep 0.2", "GROW_MB=150", "GROW_HOLD=1")
		j := start(t, g, cmd)
		_ = cmd.Wait()
		_ = j.End()
		for until := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			g.mu.Lock()
			left, stop := len(g.jobs), j.stop
			g.mu.Unlock()
			if left == 0 {
				if stop == nil {
					t.Error("it ended without a stop")
				}
				return
			}
			if time.Now().After(until) {
				t.Fatal("it still runs")
			}
		}
	})
}

func TestForkLoop(t *testing.T) {
	g := New(Options{})
	if !g.Systemd() {
		t.Skip("no systemd for the user here: " + g.why)
	}
	t.Cleanup(g.cg.close)
	cmd := command("while true; do sleep 30 & done")
	j, err := g.Start(cmd, Sandboxed)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	b, _ := os.ReadFile(filepath.Join(j.dir, "pids.current"))
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	g.mu.Lock()
	j.kill()
	g.mu.Unlock()
	_ = cmd.Wait()
	j.End()
	if n < 100 || n > boxTasks {
		t.Errorf("%d processes", n)
	}
}

func TestNoRoom(t *testing.T) {
	var none *NoRoom
	g := New(Options{NoSystemd: true, Reserve: 1 << 50})
	if _, err := g.Start(command("true"), Host); !errors.As(err, &none) || none.Own {
		t.Errorf("without free memory: %v", err)
	}
	g = New(Options{NoSystemd: true, Max: 60 << 20})
	small := command("exec "+self(t), "GROW_MB=40", "GROW_HOLD=1")
	out, err := small.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	j := start(t, g, small)
	if _, err := io.ReadFull(out, make([]byte, len(grow.Full))); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Start(command("true"), Host); !errors.As(err, &none) || !none.Own {
		t.Errorf("when Konsolai uses it itself: %v", err)
	}
	_ = small.Process.Kill()
	_ = small.Wait()
	j.End()
	cmd := command("true")
	if j, err = g.Start(cmd, Host); err != nil {
		t.Fatalf("after it ended: %v", err)
	}
	_ = cmd.Wait()
	j.End()
}

// The scope goes away with Konsolai, also after a crash: then the pipe closes.
func TestNothingIsLeftBehind(t *testing.T) {
	g := New(Options{})
	if !g.Systemd() {
		t.Skip("no systemd for the user here: " + g.why)
	}
	top := g.cg.top
	cmd := command("true")
	j := start(t, g, cmd)
	_ = cmd.Wait()
	j.End()
	g.cg.close()
	unit := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "systemd", "transient", filepath.Base(top))
	for until := time.Now().Add(5 * time.Second); exists(top) || exists(unit); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatalf("still there: %s", top)
		}
	}
	// Later commands run in the other way.
	cmd = command("exit 3")
	if j = start(t, g, cmd); j.dir != "" {
		t.Error("a group in a scope that is gone")
	}
	_ = cmd.Wait()
	j.End()
}

func BenchmarkStart(b *testing.B) {
	for name, g := range map[string]*Group{"plain": nil, "systemd": New(Options{}), "processes": New(Options{NoSystemd: true})} {
		b.Run(name, func(b *testing.B) {
			if name == "systemd" && !g.Systemd() {
				b.Skip(g.why)
			}
			for b.Loop() {
				cmd := exec.Command("/usr/bin/true")
				if g == nil {
					_ = cmd.Run()
					continue
				}
				j, err := g.Start(cmd, Host)
				if err != nil {
					b.Fatal(err)
				}
				_ = cmd.Wait()
				j.End()
			}
		})
	}
}
