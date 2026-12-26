package limits

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// cgroups is one scope of the user's systemd that is delegated to Konsolai:
//
//	konsolai-PID-N.scope/keeper  a small process that keeps the scope
//	konsolai-PID-N.scope/run     the limit for everything together
//	konsolai-PID-N.scope/run/N   one command or app
//
// Commands start directly in their group. So systemd is asked only once, a
// command costs well under a millisecond more, and nothing about it changes. The
// keeper ends with Konsolai, also after a crash, and systemd then removes the
// scope.
type cgroups struct {
	top, run string
	keeper   *exec.Cmd
	// input keeps the keeper alive. gone is closed when it ended.
	input io.WriteCloser
	gone  chan struct{}
	next  int
	app   bool
}

const (
	cgroupRoot = "/sys/fs/cgroup"
	// setupWait bounds the wait for systemd.
	setupWait = 3 * time.Second
	// The shares of the processor; the kernel's default is 100.
	lowWeight, usualWeight = "20", "100"
	// leastGap is the least memory between Konsolai's limit and the kernel's.
	leastGap = 16 << 20
)

func systemProgram(name string) string {
	for _, dir := range []string{"/usr/bin", "/bin"} {
		if p := filepath.Join(dir, name); exists(p) {
			return p
		}
	}
	return ""
}

var scopes atomic.Int64 // of this process

func openCgroups() (*cgroups, error) {
	var fs unix.Statfs_t
	if unix.Statfs(cgroupRoot, &fs) != nil || fs.Type != unix.CGROUP2_SUPER_MAGIC {
		return nil, errors.New("this system has no control groups of version 2")
	}
	run, cat := systemProgram("systemd-run"), systemProgram("cat")
	if run == "" || cat == "" || os.Getenv("XDG_RUNTIME_DIR") == "" {
		return nil, errors.New("there is no systemd for the user")
	}
	c := &cgroups{gone: make(chan struct{})}
	c.keeper = exec.Command(run, "--user", "--scope", "--quiet", "--collect", fmt.Sprintf("--unit=konsolai-%d-%d", os.Getpid(), scopes.Add(1)),
		"--description=Commands of Konsolai", "--property=Delegate=yes", "--", cat)
	for _, name := range []string{"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if v := os.Getenv(name); v != "" {
			c.keeper.Env = append(c.keeper.Env, name+"="+v)
		}
	}
	c.keeper.Dir = "/"
	c.keeper.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // Ctrl+C is not for it
	input, err := c.keeper.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := c.keeper.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := c.keeper.Start(); err != nil {
		return nil, err
	}
	c.input = input
	// cat gives the line back once it runs, and then it is in the scope.
	ready := make(chan bool, 1)
	go func() {
		_, _ = io.WriteString(input, "\n")
		_, err := bufio.NewReader(output).ReadString('\n')
		ready <- err == nil
		_ = c.keeper.Wait()
		close(c.gone)
	}()
	ok := false
	select {
	case ok = <-ready:
	case <-time.After(setupWait):
	}
	if !ok {
		c.close()
		return nil, errors.New("the systemd of the user does not answer")
	}
	if err := c.divide(); err != nil {
		c.close()
		return nil, err
	}
	return c, nil
}

// divide makes the groups in the scope and tries one start.
func (c *cgroups) divide() error {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", c.keeper.Process.Pid))
	path, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "0::/")
	if err != nil || !ok || !strings.HasPrefix(filepath.Base(path), "konsolai-") {
		return errors.New("systemd made no control group")
	}
	c.top = filepath.Join(cgroupRoot, path)
	c.run = filepath.Join(c.top, "run")
	keeper := filepath.Join(c.top, "keeper")
	for _, dir := range []string{keeper, c.run} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			return errors.New("the control group cannot be divided")
		}
	}
	if err := write(keeper, "cgroup.procs", strconv.Itoa(c.keeper.Process.Pid)); err != nil {
		return errors.New("the control group cannot be divided")
	}
	for _, dir := range []string{c.top, c.run} {
		if err := write(dir, "cgroup.subtree_control", "+memory"); err != nil {
			return errors.New("the control group cannot limit memory")
		}
		// These two can be missing.
		_ = write(dir, "cgroup.subtree_control", "+pids")
		_ = write(dir, "cgroup.subtree_control", "+cpu")
	}
	if write(c.run, "memory.max", "max") != nil || write(c.run, "memory.high", "max") != nil {
		return errors.New("the control group cannot limit memory")
	}
	_ = write(c.run, "memory.swap.max", "0")
	c.app = true
	c.setWeight(false)
	// The kernel lets nobody start a program across two login sessions.
	folder, err := c.add(&Job{})
	if err != nil {
		return errors.New("the control group cannot be divided")
	}
	defer os.Remove(folder.Name())
	defer folder.Close()
	try := exec.Command(systemProgram("cat"))
	try.SysProcAttr = &syscall.SysProcAttr{UseCgroupFD: true, CgroupFD: int(folder.Fd())}
	if err := try.Run(); err != nil {
		return errors.New("Konsolai does not run under the systemd of the user, as over SSH or on a plain console")
	}
	return nil
}

func (c *cgroups) alive() bool {
	select {
	case <-c.gone:
		return false
	default:
		return true
	}
}

// close ends the keeper. systemd removes the scope with its last process.
func (c *cgroups) close() {
	_ = c.input.Close()
	select {
	case <-c.gone:
	case <-time.After(time.Second):
		_ = c.keeper.Process.Kill()
	}
}

// add makes the group of one job and returns its open folder.
func (c *cgroups) add(j *Job) (*os.File, error) {
	c.next++
	dir := filepath.Join(c.run, strconv.Itoa(c.next))
	if err := os.Mkdir(dir, 0o755); err != nil {
		return nil, err
	}
	folder, err := os.Open(dir)
	if err != nil {
		_ = os.Remove(dir)
		return nil, err
	}
	tasks, weight := hostTasks, lowWeight
	if j.kind == Sandboxed {
		tasks = boxTasks
	}
	if j.kind == App {
		weight = usualWeight
	}
	j.dir = dir
	j.tasks = write(dir, "pids.max", strconv.Itoa(tasks)) == nil
	_ = write(dir, "cpu.weight", weight)
	_ = write(dir, "memory.oom.group", "1")
	if j.max > 0 {
		c.setLimit(dir, j.max)
	}
	return folder, nil
}

// setLimit puts the kernel's limits a little above Konsolai's own: first it only
// slows a program down, which gives Konsolai the time to stop it, and the last
// one is a wall.
func (c *cgroups) setLimit(dir string, n int64) {
	gap := max(n/20, leastGap)
	_ = write(dir, "memory.high", strconv.FormatInt(n+gap/2, 10))
	_ = write(dir, "memory.max", strconv.FormatInt(n+gap, 10))
}

func (c *cgroups) setWeight(app bool) {
	if app == c.app {
		return
	}
	c.app = app
	weight := lowWeight
	if app {
		weight = usualWeight
	}
	_ = write(c.top, "cpu.weight", weight)
}

// used is the memory of a group that only the end of its processes gives back:
// without the files that the kernel keeps only as long as there is room.
func (c *cgroups) used(dir string) int64 {
	b, _ := os.ReadFile(filepath.Join(dir, "memory.current"))
	n, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	stat, _ := os.ReadFile(filepath.Join(dir, "memory.stat"))
	return max(0, n-(number(stat, "file")-number(stat, "shmem"))-number(stat, "slab_reclaimable"))
}

func killCgroup(dir string) {
	if write(dir, "cgroup.kill", "1") == nil {
		return
	}
	// Linux before 5.14.
	for range 5 {
		b, _ := os.ReadFile(filepath.Join(dir, "cgroup.procs"))
		for _, pid := range strings.Fields(string(b)) {
			if n, _ := strconv.Atoi(pid); n > 1 {
				_ = unix.Kill(n, unix.SIGKILL)
			}
		}
	}
}

func write(dir, name, text string) error {
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

func cgroupNumber(file, name string) int64 {
	b, _ := os.ReadFile(file)
	return number(b, name)
}

// number reads the number behind a name in a file with one name in each line.
func number(b []byte, name string) int64 {
	for line := range bytes.Lines(b) {
		if rest, ok := bytes.CutPrefix(line, []byte(name+" ")); ok {
			n, _ := strconv.ParseInt(string(bytes.TrimSpace(rest)), 10, 64)
			return n
		}
	}
	return 0
}
