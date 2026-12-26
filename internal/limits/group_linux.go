package limits

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	// Most processes and threads, by Kind. Without systemd only the sandbox can
	// have a limit: on the machine the kernel counts all programs of the user.
	boxTasks  = 512
	hostTasks = 1024
	// oomScore makes the kernel take a command before the user's programs, if it
	// ever comes to that.
	oomScore = 800
	// fastest is how fast a program is expected to take memory, per second. The
	// time to the next look is what it needs for the rest at that speed.
	fastest = 8 << 30
	// The bounds of the time between two looks.
	lookSoon = 10 * time.Millisecond
	lookLate = 500 * time.Millisecond
)

// Group is what shares one limit. The zero value is not usable, see New.
type Group struct {
	reserve   int64
	noSystemd bool

	setup sync.Once
	cg    *cgroups // nil without systemd
	why   string   // why there is no systemd

	mu sync.Mutex
	// max is the setting, and limit what counts since the last start.
	max, limit int64
	scarce     bool
	jobs       map[*Job]bool
	watching   bool
	wake       chan struct{}
}

// New returns a group of its own, for tests. See Shared.
func New(o Options) *Group {
	g := &Group{max: o.Max, reserve: o.Reserve, noSystemd: o.NoSystemd, jobs: map[*Job]bool{}, wake: make(chan struct{}, 1)}
	if g.reserve == 0 {
		g.reserve = defaultReserve
	}
	return g
}

// SetMax changes the setting. 0 is half of the RAM. It counts from the next
// start.
func (g *Group) SetMax(n int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.max = n
}

func (g *Group) most() int64 {
	if g.max > 0 {
		return g.max
	}
	return memInfo("MemTotal") / 2
}

// Describe says for /status which limit and which way are active.
func (g *Group) Describe() string {
	g.prepare()
	g.mu.Lock()
	defer g.mu.Unlock()
	text := Size(g.most()) + " for all commands and apps together"
	if g.cg == nil {
		return text + ", the weaker way without systemd: " + g.why
	}
	return text
}

// Systemd reports whether the stronger way is active.
func (g *Group) Systemd() bool {
	g.prepare()
	return g.cg != nil
}

func (g *Group) prepare() {
	g.setup.Do(func() {
		if g.noSystemd {
			g.why = "it is not used here"
			return
		}
		cg, err := openCgroups()
		if err != nil {
			g.why = err.Error()
			return
		}
		g.cg = cg
	})
}

// Job is one started command or app with all its processes.
type Job struct {
	g     *Group
	kind  Kind
	pid   int
	began time.Time
	// dir is its control group, or "".
	dir string
	// tasks says that the control group limits the number of processes.
	tasks bool
	// known are its processes, by the time they began, without a control group.
	known map[int]uint64
	stop  *Stop
	ended bool
}

// Start starts cmd as cmd.Start does, and counts it from then on. The caller
// calls End after cmd.Wait. The error is a *NoRoom when too little memory is
// free.
func (g *Group) Start(cmd *exec.Cmd, kind Kind) (*Job, error) {
	g.prepare()
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.makeRoom(); err != nil {
		return nil, err
	}
	j := &Job{g: g, kind: kind}
	if g.cg != nil && g.cg.alive() {
		folder, err := g.cg.add(j)
		if err == nil {
			defer folder.Close()
			if cmd.SysProcAttr == nil {
				cmd.SysProcAttr = &syscall.SysProcAttr{}
			}
			cmd.SysProcAttr.UseCgroupFD, cmd.SysProcAttr.CgroupFD = true, int(folder.Fd())
		}
	}
	j.began = time.Now()
	if err := cmd.Start(); err != nil {
		if j.dir != "" {
			_ = os.Remove(j.dir)
		}
		return nil, err
	}
	j.pid = cmd.Process.Pid
	setOOMScore(j.pid)
	if j.dir == "" {
		j.known = map[int]uint64{}
		if p, ok := readProcess(j.pid); ok {
			j.known[j.pid] = p.start
		}
	}
	g.jobs[j] = true
	g.weigh()
	if !g.watching {
		g.watching = true
		go g.watch()
	}
	select {
	case g.wake <- struct{}{}:
	default:
	}
	return j, nil
}

// makeRoom sets the limit from what is free now.
func (g *Group) makeRoom() error {
	all, _ := g.measure()
	most := g.most()
	limit, scarce := most, false
	if free := all + memInfo("MemAvailable") - g.reserve; free < limit {
		limit, scarce = free, true
	}
	if room := limit - all; room < min(leastRoom, most/2) {
		return &NoRoom{Room: room, Own: !scarce, All: all, Limit: most, reserve: g.reserve}
	}
	g.limit, g.scarce = limit, scarce
	if g.cg != nil {
		g.cg.setLimit(limit)
	}
	return nil
}

// Inside names the first process in the sandbox, before the command starts.
func (j *Job) Inside(pid int) {
	if j == nil {
		return
	}
	setOOMScore(pid)
	// Since Linux 5.14 the kernel counts for each user namespace. Before, it
	// would count all programs of the user.
	if !j.tasks && kernelAtLeast(5, 14) {
		_ = unix.Prlimit(pid, unix.RLIMIT_NPROC, &unix.Rlimit{Cur: boxTasks, Max: boxTasks}, nil)
	}
}

// End is called when the command has ended. It returns why Konsolai stopped it,
// or nil. A process that detached itself from the command is still counted.
func (j *Job) End() *Stop {
	if j == nil {
		return nil
	}
	g := j.g
	g.mu.Lock()
	defer g.mu.Unlock()
	j.ended = true
	if j.stop == nil && j.dir != "" && cgroupNumber(j.dir+"/memory.events", "oom_kill") > 0 {
		// The kernel was faster.
		j.stop = &Stop{Used: g.limit, All: g.limit, Limit: g.limit, After: time.Since(j.began), Scarce: g.scarce}
	}
	g.forget()
	return j.stop
}

// forget drops the jobs that ended and have no process left.
func (g *Group) forget() {
	for j := range g.jobs {
		if j.ended && j.empty() {
			delete(g.jobs, j)
		}
	}
	g.weigh()
}

func (j *Job) empty() bool {
	if j.dir != "" {
		return os.Remove(j.dir) == nil || !exists(j.dir)
	}
	for pid, start := range j.known {
		if p, ok := readProcess(pid); ok && p.start == start {
			return false
		}
	}
	return true
}

// weigh gives everything the usual share of the processor while an app runs, and
// a small one otherwise.
func (g *Group) weigh() {
	if g.cg == nil {
		return
	}
	app := false
	for j := range g.jobs {
		app = app || j.kind == App
	}
	g.cg.setWeight(app)
}

func (g *Group) watch() {
	for {
		// A short command is over before the first look.
		time.Sleep(lookSoon)
		pause := g.look()
		if pause == 0 {
			return
		}
		select {
		case <-time.After(pause - lookSoon):
		case <-g.wake:
		}
	}
}

// look measures once and stops what uses the most at the limit. It returns the
// time to the next look, or 0 when nothing is left to watch.
func (g *Group) look() time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.forget()
	if len(g.jobs) == 0 {
		g.watching = false
		return 0
	}
	from := time.Now()
	all, each := g.measure()
	took := time.Since(from)
	stopping := false
	for j := range g.jobs {
		if j.stop != nil {
			// It is on its way out, so it does not count for the others.
			stopping = true
			j.kill()
			all -= each(j)
		}
	}
	if all >= g.limit {
		var most *Job
		used := int64(-1)
		for j := range g.jobs {
			if j.stop == nil {
				if n := each(j); n > used {
					most, used = j, n
				}
			}
		}
		if most != nil {
			most.stop = &Stop{Used: used, All: all, Limit: g.limit, After: time.Since(most.began), Scarce: g.scarce}
			most.kill()
			stopping = true
		}
	}
	if stopping {
		return lookSoon
	}
	pause := time.Duration(float64(g.limit-all) / fastest * float64(time.Second))
	return max(min(max(pause, lookSoon), lookLate), 3*took)
}

// measure returns the memory of everything together, and a function for that of
// one job.
func (g *Group) measure() (all int64, each func(*Job) int64) {
	if len(g.jobs) == 0 {
		return 0, func(*Job) int64 { return 0 }
	}
	loose := []*Job{} // without a control group
	for j := range g.jobs {
		if j.dir == "" {
			loose = append(loose, j)
		}
	}
	counted := map[*Job]int64{}
	if len(loose) > 0 {
		counted = countProcesses(loose, g.limit)
	}
	for _, n := range counted {
		all += n
	}
	if len(loose) < len(g.jobs) {
		all += g.cg.used(g.cg.run)
	}
	return all, func(j *Job) int64 {
		if j.dir != "" {
			return g.cg.used(j.dir)
		}
		return counted[j]
	}
}

func (j *Job) kill() {
	if j.dir != "" {
		killCgroup(j.dir)
		return
	}
	// A program can start another one meanwhile.
	for range 5 {
		found := findProcesses([]*Job{j})[j]
		if len(found) == 0 {
			return
		}
		for _, p := range found {
			_ = unix.Kill(p.pid, unix.SIGKILL)
		}
	}
}

func setOOMScore(pid int) {
	_ = os.WriteFile(fmt.Sprintf("/proc/%d/oom_score_adj", pid), []byte(strconv.Itoa(oomScore)), 0)
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// memInfo reads one line of /proc/meminfo, in bytes.
func memInfo(name string) int64 {
	b, _ := os.ReadFile("/proc/meminfo")
	return kilobytes(b, name)
}

// kilobytes reads the number behind "name:", which is in kB.
func kilobytes(b []byte, name string) int64 {
	for line := range bytes.Lines(b) {
		if rest, ok := bytes.CutPrefix(line, []byte(name+":")); ok {
			n, _ := strconv.ParseInt(string(bytes.TrimSpace(bytes.TrimSuffix(bytes.TrimSpace(rest), []byte("kB")))), 10, 64)
			return n << 10
		}
	}
	return 0
}

func kernelAtLeast(major, minor int) bool {
	var u unix.Utsname
	if unix.Uname(&u) != nil {
		return false
	}
	var a, b int
	_, _ = fmt.Sscanf(unix.ByteSliceToString(u.Release[:]), "%d.%d", &a, &b)
	return a > major || a == major && b >= minor
}
