package limits

import (
	"bytes"
	"cmp"
	"context"
	"errors"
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
	// scanEvery is the time between two looks through all programs of the
	// computer, without systemd. The looks between them follow the known ones.
	scanEvery = 500 * time.Millisecond
	// waitTurn is the time between two tries to start while another command has
	// the only place.
	waitTurn = 100 * time.Millisecond
	// lateFor is how long the memory of a command that is gone may still be in the
	// sum without counting. The kernel frees it a moment later when another
	// program, such as top, was just reading that process.
	lateFor = time.Second
)

// Group is what shares one limit. The zero value is not usable, see New.
type Group struct {
	reserve   int64
	noSystemd bool
	free      func() int64

	setup sync.Once
	cg    *cgroups // nil without systemd
	why   string   // why there is no systemd

	mu sync.Mutex
	// max is the setting, and limit what counts since the last start.
	max, limit int64
	scarce     bool
	// tight says that the last start was a command that got only a small limit of
	// its own, because the computer is low on memory.
	tight    bool
	jobs     map[*Job]bool
	watching bool
	wake     chan struct{}
	// scanned is when all programs were looked through.
	scanned time.Time
	// late is the memory that the control groups had when they were removed, and
	// lateUntil when it counts again if it is still there, as shared memory can be.
	late      int64
	lateUntil time.Time
}

// New returns a group of its own, for tests. See Shared.
func New(o Options) *Group {
	g := &Group{max: o.Max, reserve: o.Reserve, noSystemd: o.NoSystemd, free: o.Free, jobs: map[*Job]bool{}, wake: make(chan struct{}, 1)}
	if g.reserve == 0 {
		g.reserve = defaultReserve
	}
	if g.free == nil {
		g.free = func() int64 { return memInfo("MemAvailable") }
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
	if all, _ := g.measure(); g.low(all) {
		text += fmt.Sprintf(", but the PC is low on memory now: commands run one at a time with %s each, and no app starts", Size(g.small()))
	}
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
	// max is its own limit, or 0. small says that it has one because the computer
	// is low on memory.
	max   int64
	small bool
	stop  *Stop
	ended bool
}

// Start starts cmd as cmd.Start does, and counts it from then on. The caller
// calls End after cmd.Wait. The error is a *NoRoom when too little memory is
// free. On a computer that is low on memory it waits until no other command
// runs, or ctx ends. See Turn for a command with a time limit.
func (g *Group) Start(ctx context.Context, cmd *exec.Cmd, kind Kind) (*Job, error) {
	return g.StartWithin(ctx, cmd, kind, 0)
}

// StartWithin is Start for something that gets at most this much memory for
// itself, or what is left with leastRoom for another command. With less than half
// of most and less than leastOwn, and on a computer that is low on memory, it
// does not start, and does not wait. 0 is Start.
func (g *Group) StartWithin(ctx context.Context, cmd *exec.Cmd, kind Kind, most int64) (*Job, error) {
	g.prepare()
	g.mu.Lock()
	defer g.mu.Unlock()
	if most > 0 {
		if all, _ := g.measure(); g.low(all) {
			return nil, &NoRoom{Free: g.free()}
		}
	}
	own, err := g.waitRoom(ctx, kind, nil)
	if err != nil {
		return nil, err
	}
	j := &Job{g: g, kind: kind, max: own, small: own > 0}
	if most > 0 && !j.small {
		all, _ := g.measure()
		if j.max = min(most, g.limit-all-leastRoom); j.max < min(most/2, leastOwn) {
			return nil, &NoRoom{Free: g.free()}
		}
	}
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
	// The sandbox waits for Inside before the command in it starts.
	early := false
	if kind == Sandboxed {
		err = cmd.Start()
	} else {
		early, err = startWithPriority(cmd)
	}
	if err != nil {
		if j.dir != "" {
			_ = os.Remove(j.dir)
		}
		return nil, err
	}
	j.pid = cmd.Process.Pid
	if !early {
		setOOMScore(j.pid)
	}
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

// Turn waits until a command can start, so that the wait takes nothing from the
// command's own time. waiting is called when it has to wait. The error is as for
// Start.
func (g *Group) Turn(ctx context.Context, waiting func()) error {
	g.prepare()
	g.mu.Lock()
	defer g.mu.Unlock()
	_, err := g.waitRoom(ctx, Host, waiting)
	return err
}

// waitRoom is makeRoom that waits while another command has the only place.
func (g *Group) waitRoom(ctx context.Context, kind Kind, waiting func()) (own int64, err error) {
	for {
		own, err = g.makeRoom(kind)
		var none *NoRoom
		if !errors.As(err, &none) || !none.Busy {
			return own, err
		}
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				err = ctx.Err()
			}
			return 0, err
		}
		g.mu.Unlock()
		if waiting != nil {
			waiting()
			waiting = nil
		}
		select {
		case <-ctx.Done():
		case <-time.After(waitTurn):
		}
		g.mu.Lock()
	}
}

// Room says whether one more command fits beside what runs now.
func (g *Group) Room() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	all, _ := g.measure()
	_, _, enough := g.normal(all)
	return enough
}

// normal is the usual limit from what is free now. enough says that it leaves
// room for one more command.
func (g *Group) normal(all int64) (limit int64, scarce, enough bool) {
	most := g.most()
	limit = most
	if free := all + g.free() - g.reserve; free < limit {
		limit, scarce = free, true
	}
	return limit, scarce, limit-all >= min(leastRoom, most/2)
}

// low reports that other programs leave too little for the usual limit.
func (g *Group) low(all int64) bool {
	_, scarce, enough := g.normal(all)
	return scarce && !enough
}

// small is what a command gets then.
func (g *Group) small() int64 { return min(smallRoom, g.most()) }

// makeRoom sets the limit from what is free now. On a computer that is low on
// memory it returns the limit that the command has for itself. An app that runs
// keeps the limit that it started with.
func (g *Group) makeRoom(kind Kind) (own int64, err error) {
	all, _ := g.measure()
	limit, scarce, enough := g.normal(all)
	switch {
	case enough:
	case !scarce:
		return 0, &NoRoom{Own: true, All: all, Limit: limit}
	default:
		free := g.free()
		if free < leastFree {
			return 0, &NoRoom{Free: free}
		}
		if kind == App {
			return 0, &NoRoom{Free: free, App: true}
		}
		for j := range g.jobs {
			if j.kind != App && !j.ended {
				return 0, &NoRoom{Free: free, Busy: true}
			}
		}
		own = g.small()
		limit = all + own
		if len(g.jobs) > 0 {
			limit = max(limit, g.limit)
		}
	}
	g.limit, g.scarce, g.tight = limit, scarce, own > 0
	if g.cg != nil {
		g.cg.setLimit(g.cg.run, limit)
	}
	return own, nil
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
		limit := cmp.Or(j.max, g.limit)
		j.stop = &Stop{Used: limit, All: limit, Limit: limit, After: time.Since(j.began), Scarce: g.scarce, Small: j.small}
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
		had := j.g.cg.used(j.dir)
		if os.Remove(j.dir) != nil {
			return !exists(j.dir)
		}
		if now := time.Now(); had > 0 {
			if now.After(j.g.lateUntil) {
				j.g.late = 0
			}
			j.g.late, j.g.lateUntil = j.g.late+had, now.Add(lateFor)
		}
		return true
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

// look measures once and stops what is too much at the limit. It returns the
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
	all, used := g.measure()
	took := time.Since(from)
	if g.scanned.After(from) && listsChildren() {
		took = 0 // the next looks are quick ones
	}
	stopping, left := false, g.limit-all
	var running []*Job
	for j := range g.jobs {
		runs := j.runs()
		if runs && j.stop == nil && j.max > 0 {
			if left = min(left, j.max-used[j]); used[j] >= j.max {
				j.stop = &Stop{Used: used[j], All: used[j], Limit: j.max, After: time.Since(j.began), Scarce: j.small, Small: j.small}
			}
		}
		if j.stop != nil {
			stopping = true
			j.kill()
		}
		if runs && j.stop == nil {
			running = append(running, j)
			continue
		}
		// It is on its way out, so it does not count for the others: that is what it
		// had when all were measured, not what is left of it now.
		all -= used[j]
	}
	if all >= g.limit && len(running) > 0 {
		j := g.next(running, used)
		j.stop = &Stop{Used: used[j], All: all, Limit: g.limit, After: time.Since(j.began), Scarce: g.scarce}
		if g.tight && j.small {
			// The others left it less than its own limit: it got what it had.
			j.stop.All, j.stop.Limit, j.stop.Small = used[j], used[j], true
		}
		j.kill()
		stopping = true
	}
	if stopping {
		return lookSoon
	}
	pause := time.Duration(float64(left) / fastest * float64(time.Second))
	return max(min(max(pause, lookSoon), lookLate), 3*took)
}

// next is what is stopped when everything together reaches the limit: the one that
// uses the most. On a computer that is low on memory it is the command. An app
// that ran before is only stopped when it is too much without the command.
func (g *Group) next(running []*Job, used map[*Job]int64) *Job {
	most := running[0]
	for _, j := range running {
		if g.tight && j.small {
			return j
		}
		if used[j] > used[most] {
			most = j
		}
	}
	return most
}

// runs reports whether a process of it is left, which is not so between its end
// and End.
func (j *Job) runs() bool {
	if j.dir != "" {
		return cgroupNumber(j.dir+"/cgroup.events", "populated") > 0
	}
	return len(j.known) > 0
}

// measure returns the memory of everything together, and that of each job.
func (g *Group) measure() (all int64, each map[*Job]int64) {
	each = map[*Job]int64{}
	if len(g.jobs) == 0 {
		return 0, each
	}
	loose := []*Job{} // without a control group
	for j := range g.jobs {
		if j.dir == "" {
			loose = append(loose, j)
		}
	}
	if len(loose) > 0 {
		if time.Since(g.scanned) >= scanEvery || !listsChildren() {
			each = countProcesses(findProcesses(loose), g.limit)
			g.scanned = time.Now()
		} else {
			each = countProcesses(followProcesses(loose), g.limit)
		}
	}
	for _, n := range each {
		all += n
	}
	if len(loose) < len(g.jobs) {
		// The kernel gives one number at a time. The lower one of before and after
		// counts: what grows or ends meanwhile must not add to the others.
		together, jobs := g.cg.used(g.cg.run), int64(0)
		for j := range g.jobs {
			if j.dir != "" {
				each[j] = g.cg.used(j.dir)
				jobs += each[j]
			}
		}
		together = min(together, g.cg.used(g.cg.run))
		if time.Now().Before(g.lateUntil) {
			together -= min(g.late, max(0, together-jobs))
		}
		all += together
	}
	return all, each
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
