package limits

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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

// command is a shell command. The variables are set in the shell: Konsolai's own
// program, here the test binary, runs before it and would grow itself with them.
func command(line string, vars ...string) *exec.Cmd {
	if len(vars) > 0 {
		line = "export " + strings.Join(vars, " ") + "; " + line
	}
	cmd := exec.Command("bash", "-c", line)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

func self(t *testing.T) string { return "'" + grow.Program(t) + "'" }

func start(t *testing.T, g *Group, cmd *exec.Cmd) *Job {
	t.Helper()
	j, err := g.Start(context.Background(), cmd, Host)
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

// The look between two scans finds what the known processes started, also in a
// session of its own, and forgets what ended.
func TestFollowProcesses(t *testing.T) {
	if !listsChildren() {
		t.Skip("this kernel does not list the children of a process")
	}
	cmd := command("setsid -w bash -c 'echo ready; sleep 30 & wait'; true")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p, _ := readProcess(cmd.Process.Pid)
	j := &Job{pid: p.pid, known: map[int]uint64{p.pid: p.start, 1 << 30: 1}}
	t.Cleanup(func() { j.kill(); _ = cmd.Wait() })
	if _, err := io.ReadFull(out, make([]byte, 6)); err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		names := map[string]int{}
		for _, p := range followProcesses([]*Job{j})[j] {
			b, _ := os.ReadFile("/proc/" + strconv.Itoa(p.pid) + "/comm")
			names[strings.TrimSpace(string(b))]++
		}
		if names["bash"] == 2 && names["sleep"] == 1 {
			break
		}
		if time.Now().After(until) {
			t.Fatalf("found %v", names)
		}
	}
	if _, there := j.known[1<<30]; there || len(j.known) != 3 {
		t.Errorf("known %v", j.known)
	}
}

// The larger one is stopped, and the other goes on. The small one takes some MB
// more than its size, and the large one only starts while half of the limit is free.
func TestTwoShareTheLimit(t *testing.T) {
	ways(t, 160<<20, func(t *testing.T, g *Group) {
		small := command("exec "+self(t), "GROW_MB=40", "GROW_HOLD=1")
		out, err := small.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		first := start(t, g, small)
		if _, err := io.ReadFull(out, make([]byte, len(grow.Full))); err != nil {
			t.Fatal(err)
		}
		large := command("exec "+self(t), "GROW_MB=140", "GROW_HOLD=1") // alone it would fit
		second := start(t, g, large)
		_ = large.Wait()
		stop := second.End()
		if stop == nil || !stop.shared() || stop.Used >= 160<<20 { // a late look finds it full, but below the limit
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
		if got, _ := run("cat /proc/$$/oom_score_adj /proc/self/oom_score_adj; cut -d' ' -f5 /proc/$$/stat; echo $$", nil); !strings.HasSuffix(got, strconv.Itoa(oomScore)+"\n"+field(got, 2)+"\n"+field(got, 3)+"\n") || field(got, 2) != field(got, 3) {
			t.Errorf("score or process group: %q", got)
		}
		if _, err := g.Start(context.Background(), exec.Command("/nosuchprogram"), Host); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("a program that is not there: %v", err)
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.forget(); len(g.jobs) != 0 {
			t.Errorf("%d jobs left", len(g.jobs))
		}
	})
}

// A process that the command starts at once has the priority too, also when the
// computer is busy. Before, it could be faster than Konsolai.
func TestPriorityBeforeTheCommand(t *testing.T) {
	ways(t, 0, func(t *testing.T, g *Group) {
		for _, kind := range []Kind{Host, App} {
			for range 10 {
				cmd := command("cat /proc/self/oom_score_adj; tr '\\0' ' ' < /proc/$$/cmdline; echo; echo $0")
				cmd.Args[0] = "named"
				var out bytes.Buffer
				cmd.Stdout, cmd.Stderr = &out, &out
				j, err := g.Start(context.Background(), cmd, kind)
				if err != nil {
					t.Fatal(err)
				}
				if len(cmd.Args) != 3 || cmd.Args[0] != "named" || filepath.Base(cmd.Path) != "bash" {
					t.Fatalf("the caller's command changed: %q %q", cmd.Path, cmd.Args)
				}
				_ = cmd.Wait()
				_ = j.End()
				if got := out.String(); !strings.HasPrefix(got, strconv.Itoa(oomScore)+"\nnamed -c ") || !strings.HasSuffix(got, "\nnamed\n") {
					t.Fatalf("priority or name: %q", got)
				}
			}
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
	j, err := g.Start(context.Background(), cmd, Sandboxed)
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
	g := New(Options{NoSystemd: true, Max: 60 << 20})
	small := command("exec "+self(t), "GROW_MB=40", "GROW_HOLD=1")
	out, err := small.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	j := start(t, g, small)
	if _, err := io.ReadFull(out, make([]byte, len(grow.Full))); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Start(context.Background(), command("true"), Host); !errors.As(err, &none) || !none.Own {
		t.Errorf("when Konsolai uses it itself: %v", err)
	}
	_ = small.Process.Kill()
	_ = small.Wait()
	j.End()
	cmd := command("true")
	if j, err = g.Start(context.Background(), cmd, Host); err != nil {
		t.Fatalf("after it ended: %v", err)
	}
	_ = cmd.Wait()
	j.End()
}

// free is a settable amount of free memory.
func free(mb int64) (*atomic.Int64, func() int64) {
	n := &atomic.Int64{}
	n.Store(mb << 20)
	return n, n.Load
}

// With little free memory commands still run, each with a small limit of its
// own. No app starts, and below the last border nothing does.
func TestLowMemory(t *testing.T) {
	now, get := free(511)
	g := New(Options{NoSystemd: true, Max: 8 << 30, Free: get})
	var none *NoRoom
	for _, kind := range []Kind{Host, Sandboxed, App} {
		if _, err := g.Start(context.Background(), command("true"), kind); !errors.As(err, &none) || none.App || none.Busy || none.Own || none.Free != 511<<20 {
			t.Errorf("with 511 MB: %v", err)
		}
	}
	for _, mb := range []int64{512, 2048 + 255} {
		now.Store(mb << 20)
		if _, err := g.Start(context.Background(), command("true"), App); !errors.As(err, &none) || !none.App {
			t.Errorf("an app with %d MB: %v", mb, err)
		}
		for _, kind := range []Kind{Host, Sandboxed} {
			cmd := command("exit 3")
			j, err := g.Start(context.Background(), cmd, kind)
			if err != nil {
				t.Fatalf("with %d MB: %v", mb, err)
			}
			if _ = cmd.Wait(); j.max != 256<<20 || j.End() != nil || cmd.ProcessState.ExitCode() != 3 {
				t.Errorf("with %d MB: limit %d, exit %d", mb, j.max, cmd.ProcessState.ExitCode())
			}
		}
		if d := g.Describe(); !strings.Contains(d, "low on memory now") {
			t.Error(d)
		}
	}
	now.Store((2048 + 256) << 20)
	cmd := command("true")
	if j := start(t, g, cmd); j.max != 0 || g.limit != 256<<20 {
		t.Errorf("with just enough: own limit %d, all %d", j.max, g.limit)
	}
	_ = cmd.Wait()
	if d := g.Describe(); strings.Contains(d, "low on memory") {
		t.Error(d)
	}
}

// besideApp runs a test on a computer that is low on memory, so that a command
// gets 80 MB, beside an app of 20 MB that started before. grow lets the app grow
// by more MB, and full waits until it did.
func besideApp(t *testing.T, more int, test func(t *testing.T, g *Group, app *Job, grow, full func())) {
	ways(t, 80<<20, func(t *testing.T, g *Group) {
		now, get := free(100 << 10)
		g.free = get
		cmd := command(self(t)+" & read -r; GROW_MB="+strconv.Itoa(more)+" exec "+self(t), "GROW_MB=20", "GROW_HOLD=1")
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		app, err := g.Start(context.Background(), cmd, App)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = unix.Kill(-app.pid, unix.SIGKILL); _ = cmd.Wait(); app.End() })
		full := func() {
			if _, err := io.ReadFull(out, make([]byte, len(grow.Full))); err != nil {
				t.Fatal(err)
			}
		}
		full()
		now.Store(600 << 20)
		test(t, g, app, func() {
			if _, err := io.WriteString(in, "\n"); err != nil {
				t.Fatal(err)
			}
		}, full)
	})
}

// stopOf is why a job was stopped, while it can still run.
func stopOf(j *Job) *Stop {
	j.g.mu.Lock()
	defer j.g.mu.Unlock()
	return j.stop
}

// The small limit stops the command and not an app that runs beside it, also when
// the app took more since the command started and everything together is full
// before the command has its 80 MB. The reason is the same.
func TestLowMemoryStopsTheCommand(t *testing.T) {
	for _, c := range []struct {
		name  string
		more  int
		least int64
	}{{"idle", 0, 60}, {"grown", 50, 5}} {
		t.Run(c.name, func(t *testing.T) {
			besideApp(t, c.more, func(t *testing.T, g *Group, app *Job, grow, full func()) {
				cmd := command("read -r; exec "+self(t), "GROW_MB=200")
				in, err := cmd.StdinPipe()
				if err != nil {
					t.Fatal(err)
				}
				j := start(t, g, cmd)
				if c.more > 0 {
					grow()
					full()
				}
				_, _ = io.WriteString(in, "\n")
				_ = cmd.Wait()
				stop := j.End()
				if stop == nil || !stop.Small || stop.Limit < c.least<<20 || stop.Limit > 80<<20 { // a late look finds more
					t.Fatalf("stop %+v", stop)
				}
				if want := "Stopped at " + Size(stop.Limit) + " of memory after "; !strings.HasPrefix(stop.Error(), want) || !strings.Contains(stop.Error(), "Your PC is low on memory") {
					t.Error(stop.Error())
				}
				if !strings.Contains(stop.Model(), "do not change the code because of it") {
					t.Error(stop.Model())
				}
				if j.dir != "" && cgroupNumber(g.cg.run+"/memory.events", "oom_kill") > 0 {
					t.Error("the kernel was faster")
				}
				// The app goes on, also once the memory of the command is free.
				time.Sleep(5 * lookSoon)
				if stop := stopOf(app); stop != nil || unix.Kill(app.pid, 0) != nil {
					t.Errorf("the app was stopped too: %+v", stop)
				}
			})
		})
	}
}

// The limit for everything stays: an app that is too much for it without the
// command is stopped as before, after the command and with its own reason.
func TestLowMemoryStillLimitsTheApp(t *testing.T) {
	besideApp(t, 180, func(t *testing.T, g *Group, app *Job, grow, _ func()) {
		cmd := command("sleep 20")
		j := start(t, g, cmd)
		g.mu.Lock()
		limit := g.limit
		g.mu.Unlock()
		grow()
		_ = cmd.Wait()
		if stop := j.End(); stop == nil || !stop.Small {
			t.Errorf("the command: %+v", stop)
		}
		var stop *Stop
		for until := time.Now().Add(20 * time.Second); stop == nil && time.Now().Before(until); time.Sleep(lookSoon) {
			stop = stopOf(app)
		}
		if stop == nil || stop.Small || stop.Limit != limit || stop.All < limit {
			t.Errorf("the app: %+v, with a limit of %d", stop, limit)
		}
	})
}

// A limit of its own counts for all processes of a job, long before the limit for
// everything. What runs beside it goes on.
func TestStartWithin(t *testing.T) {
	ways(t, 2<<30, func(t *testing.T, g *Group) {
		beside := start(t, g, command("sleep 30"))
		if beside.max != 0 {
			t.Fatalf("a limit of its own: %d", beside.max)
		}
		// Neither of the two reaches 100 MB.
		cmd := command("setsid "+self(t)+" & "+self(t)+"; wait", "GROW_MB=80", "GROW_HOLD=1")
		j, err := g.StartWithin(context.Background(), cmd, Sandboxed, 100<<20)
		if err != nil {
			t.Fatal(err)
		}
		if j.dir != "" {
			high, _ := os.ReadFile(j.dir + "/memory.high")
			most, _ := os.ReadFile(j.dir + "/memory.max")
			if string(high) != "113246208\n" || string(most) != "121634816\n" {
				t.Errorf("the kernel's limits are %s and %s", high, most)
			}
		}
		_ = cmd.Wait()
		stop := j.End()
		if stop == nil || stop.Limit != 100<<20 || stop.Small || stop.Scarce || !strings.HasPrefix(stop.Error(), "Stopped at 100 MB of memory after ") {
			t.Errorf("stop %+v", stop)
		}
		if beside.stop != nil || unix.Kill(beside.pid, 0) != nil {
			t.Error("what ran beside it was stopped too")
		}
	})
}

// It gets what is left with room for one more command, and does not start when
// that is less than half.
func TestStartWithinNeedsRoom(t *testing.T) {
	now, get := free(2048 + 256 + 400)
	g := New(Options{NoSystemd: true, Max: 8 << 30, Free: get})
	cmd := command("true")
	j, err := g.StartWithin(context.Background(), cmd, Sandboxed, 700<<20)
	if err != nil || j.max != 400<<20 {
		t.Fatalf("%+v %v", j, err)
	}
	_ = cmd.Wait()
	j.End()
	var none *NoRoom
	for _, mb := range []int64{2048 + 256 + 349, 600} {
		now.Store(mb << 20)
		if _, err := g.StartWithin(context.Background(), command("true"), Sandboxed, 700<<20); !errors.As(err, &none) {
			t.Errorf("with %d MB: %v", mb, err)
		}
	}
}

// Something that may have much starts with less, and never gets more than the
// setting and the free memory leave.
func TestStartWithinOfMuch(t *testing.T) {
	const most = 4096
	for name, c := range map[string]struct{ max, free, want int64 }{
		"all of it":          {8192, 2048 + 256 + most, most},
		"the free memory":    {8192, 2048 + 256 + 1000, 1000},
		"the setting":        {3000, 16000, 3000 - 256},
		"just enough":        {8192, 2048 + 256 + 768, 768},
		"too little is free": {8192, 2048 + 256 + 767, 0},
		"a small setting":    {1000, 16000, 0},
	} {
		_, get := free(c.free)
		g := New(Options{NoSystemd: true, Max: c.max << 20, Free: get})
		cmd := command("true")
		j, err := g.StartWithin(context.Background(), cmd, Sandboxed, most<<20)
		if c.want == 0 {
			if !errors.As(err, new(*NoRoom)) {
				t.Errorf("%s: %+v %v", name, j, err)
			}
			continue
		}
		if err != nil || j.max != c.want<<20 {
			t.Errorf("%s: %+v %v, want %d MB", name, j, err, c.want)
			continue
		}
		_ = cmd.Wait()
		j.End()
	}
}

// Commands run one at a time then. The next one waits, also for a command that
// started before, but not for an app.
func TestLowMemoryOneAtATime(t *testing.T) {
	now, get := free(100 << 10)
	g := New(Options{NoSystemd: true, Free: get})
	first := command("sleep 0.6")
	j := start(t, g, first)
	now.Store(600 << 20)

	short, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	var none *NoRoom
	if _, err := g.Start(short, command("true"), Host); !errors.As(err, &none) || !none.Busy {
		t.Errorf("no turn in time: %v", err)
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := g.Start(gone, command("true"), Host); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped while it waits: %v", err)
	}
	go func() { _ = first.Wait(); j.End() }()
	said, from := 0, time.Now()
	if err := g.Turn(context.Background(), func() { said++ }); err != nil || said != 1 || time.Since(from) < 100*time.Millisecond {
		t.Errorf("%v, said %d times, after %v", err, said, time.Since(from))
	}
	var mu sync.Mutex
	var most, runs int
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() {
			cmd := command("sleep 0.05")
			j, err := g.Start(context.Background(), cmd, Sandboxed)
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			runs++
			most = max(most, runs)
			mu.Unlock()
			_ = cmd.Wait()
			mu.Lock()
			runs--
			mu.Unlock()
			j.End()
		})
	}
	all.Wait()
	if most != 1 {
		t.Errorf("%d commands at a time", most)
	}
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
				j, err := g.Start(context.Background(), cmd, Host)
				if err != nil {
					b.Fatal(err)
				}
				_ = cmd.Wait()
				j.End()
			}
		})
	}
}
