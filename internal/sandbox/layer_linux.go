package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	// deathWait bounds the wait for a killed box; a process stuck in the
	// kernel can outlast it, and the layer is then dropped.
	deathWait = 10 * time.Second
	// outputWait bounds the time the caller's writer gets after the box is gone.
	outputWait = 5 * time.Second
)

// layer is one staging layer on disk:
//
//	dir/up     the overlay's upper folder: every write of the box
//	dir/work   overlayfs' own scratch
//	dir/view, dir/lower   mount points of the unshare method
//	dir/tmp, dir/home     /tmp and the home folder of the box
//	dir/etc    generated passwd and group files, and one empty file
type layer struct {
	e      *engine
	turn   Turn
	method string
	dir    string
	cache  string
	gomod  goMod
	locks  []*os.File
	ro     []mount
	path   []string
	env    []string
	// extraRO is one more read-only mount, for the attack tests.
	extraRO []mount

	// git is set in a layer that runs only git.
	git *gitBox

	mu   ctxLock
	gone bool
	plan []string
	// outside are plan files the layer can never copy, with the reason.
	outside []Refusal
	// base is the project's version of a path when the layer last agreed with
	// it. index has every other file, as the first command found it.
	base  map[string]fingerprint
	index *projectIndex
	// mirror are project files copied into the layer because a replaced folder
	// would hide them.
	mirror map[string]bool
	// staleWork says the upper folder was edited since the last command.
	staleWork bool
}

// goMod is the module cache overlay: the user's real cache below, a private
// folder above. real is "" when the user has none.
type goMod struct{ real, dir string }

func (e *engine) open(ctx context.Context, t Turn, method, state string) (*layer, error) {
	if err := os.MkdirAll(state, 0o700); err != nil {
		return nil, err
	}
	// The gate keeps a second Konsolai from sweeping a folder that is just
	// being created.
	gate, err := waitLock(ctx, filepath.Join(state, "gate"))
	if err != nil {
		return nil, err
	}
	defer gate.Close()
	sweep(state, "turn-")
	dir, err := os.MkdirTemp(state, "turn-")
	if err != nil {
		return nil, err
	}
	l := &layer{e: e, turn: t, method: method, dir: dir, mu: make(ctxLock, 1), base: map[string]fingerprint{}, mirror: map[string]bool{}}
	fail := func(err error) (*layer, error) {
		_ = l.Close()
		return nil, err
	}
	lock, err := tryLock(filepath.Join(dir, "lock"))
	if err != nil {
		return fail(err)
	}
	l.locks = append(l.locks, lock)
	for _, d := range []string{"up", "work", "view", "lower", "tmp", "home", "etc"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			return fail(err)
		}
	}
	fi, err := os.Stat(t.Project)
	if err != nil {
		return fail(err)
	}
	// The merged project folder shows the mode of the upper one.
	if err := os.Chmod(filepath.Join(dir, "up"), fi.Mode().Perm()|0o700); err != nil {
		return fail(err)
	}
	ids := fmt.Sprintf(":x:%d:%d:user:%s:/bin/bash\n", e.uid, e.gid, boxHome)
	for name, text := range map[string]string{
		"passwd": "root:x:0:0:root:/root:/bin/bash\nuser" + ids,
		"group":  "root:x:0:\nuser:x:" + strconv.Itoa(e.gid) + ":\n",
		"empty":  "",
	} {
		if err := os.WriteFile(filepath.Join(dir, "etc", name), []byte(text), 0o444); err != nil {
			return fail(err)
		}
	}
	// Private caches live next to the turns, one set per project.
	l.cache = filepath.Join(state, "cache")
	if t.Throwaway {
		l.cache = filepath.Join(dir, "cache")
	}
	if err := os.MkdirAll(l.cache, 0o700); err != nil {
		return fail(err)
	}
	if err := l.openGoMod(state); err != nil {
		return fail(err)
	}
	l.ro, l.path, l.env = userTools(e.home, os.Getenv("PATH"))
	return l, nil
}

// openGoMod prepares the module cache. One upper folder can be mounted once,
// so only the first layer of a project uses the lasting one.
func (l *layer) openGoMod(state string) error {
	l.gomod = goMod{real: goModCache(l.e.home), dir: filepath.Join(l.dir, "gomod")}
	if !l.turn.Throwaway {
		name := "gomod"
		if l.gomod.real != "" {
			// overlayfs refuses an upper folder that was used over another
			// lower folder, so a recreated cache gets a new one.
			var st unix.Stat_t
			if err := unix.Stat(l.gomod.real, &st); err != nil {
				return err
			}
			name = fmt.Sprintf("gomod-%x-%x", st.Dev, st.Ino)
		}
		lock, err := tryLock(filepath.Join(state, name+".lock"))
		if err == nil {
			l.locks = append(l.locks, lock)
			l.gomod.dir = filepath.Join(state, name)
		} else if !errors.Is(err, unix.EWOULDBLOCK) {
			return err
		}
	}
	for _, d := range []string{"up", "work", "view", "lower"} {
		if err := os.MkdirAll(filepath.Join(l.gomod.dir, d), 0o700); err != nil {
			return err
		}
	}
	return nil
}

// tryLock takes the lock of a file or fails with EWOULDBLOCK.
func tryLock(p string) (*os.File, error) {
	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE|unix.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if !errors.Is(err, unix.EINTR) {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func waitLock(ctx context.Context, p string) (*os.File, error) {
	for {
		f, err := tryLock(p)
		if !errors.Is(err, unix.EWOULDBLOCK) {
			return f, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// ctxLock is a mutex whose wait can be cancelled.
type ctxLock chan struct{}

func (c ctxLock) lock(ctx context.Context) error {
	select {
	case c <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c ctxLock) Lock()   { c <- struct{}{} }
func (c ctxLock) Unlock() { <-c }

// sweep removes the folders a crashed Konsolai left. One in use holds its lock.
func sweep(state, prefix string) {
	old, _ := os.ReadDir(state)
	for _, d := range old {
		if !d.IsDir() || !strings.HasPrefix(d.Name(), prefix) {
			continue
		}
		dir := filepath.Join(state, d.Name())
		lock, err := tryLock(filepath.Join(dir, "lock"))
		if err != nil {
			continue
		}
		_ = removeTree(dir)
		lock.Close()
	}
}

func (l *layer) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gone = true
	l.index.stop()
	err := removeTree(l.dir)
	for _, f := range l.locks {
		f.Close()
	}
	l.locks = nil
	return err
}

// Run implements Layer.
func (l *layer) Run(ctx context.Context, c Command) (Outcome, error) {
	if err := l.mu.lock(ctx); err != nil {
		return Outcome{}, err
	}
	defer l.mu.Unlock()
	if l.gone {
		return Outcome{}, ErrLayerGone
	}
	if err := ctx.Err(); err != nil {
		return Outcome{}, err
	}
	if c.Dir == "" {
		c.Dir = l.turn.Project
	}
	c.Dir = filepath.Clean(c.Dir)
	if !contains(l.turn.Project, c.Dir) && !contains("/tmp", c.Dir) {
		return Outcome{}, fmt.Errorf("sandbox: %s is outside the project", c.Dir)
	}
	if err := l.fingerprintPlan(); err != nil {
		return Outcome{}, err
	}
	if l.index == nil && !c.ReadOnly {
		index, err := l.startIndex()
		if err != nil {
			return Outcome{}, err
		}
		l.index = index
	}
	type result struct {
		out Outcome
		err error
	}
	done := make(chan result, 1)
	go func() {
		// The kernel kills the box when the thread that started it ends, so
		// this goroutine keeps its thread until the box is gone.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		out, err := l.start(ctx, c)
		done <- result{out, err}
	}()
	r := <-done
	return r.out, r.err
}

// args builds the bubblewrap command line. The descriptors are the ones start
// passes: 3 status, 4 block, 5 seccomp.
func (l *layer) args(c Command) []string {
	a := []string{
		"--unshare-user", "--uid", strconv.Itoa(l.e.uid), "--gid", strconv.Itoa(l.e.gid),
		"--unshare-pid", "--unshare-ipc", "--unshare-uts", "--new-session", "--die-with-parent", "--cap-drop", "ALL",
		"--json-status-fd", "3", "--block-fd", "4", "--seccomp", "5",
	}
	if l.e.tools.disableUserns {
		a = append(a, "--disable-userns")
	}
	if !c.Network {
		a = append(a, "--unshare-net")
	}
	a = append(a, systemArgs(l.e.home, c.Network)...)
	in := func(name string) string { return filepath.Join(l.dir, name) }
	a = append(a, "--ro-bind", in("etc/passwd"), "/etc/passwd", "--ro-bind", in("etc/group"), "/etc/group",
		"--bind", in("tmp"), "/tmp", "--bind", in("tmp"), "/var/tmp", "--dir", "/run",
		"--bind", in("home"), boxHome, "--bind", l.cache, boxCache)
	overlay := func(src, dir, dst string) {
		if l.method == methodOverlay {
			a = append(a, "--overlay-src", src, "--overlay", filepath.Join(dir, "up"), filepath.Join(dir, "work"), dst)
		} else {
			a = append(a, "--bind", filepath.Join(dir, "view"), dst)
		}
	}
	if l.gomod.real == "" {
		a = append(a, "--bind", filepath.Join(l.gomod.dir, "up"), boxGoMod)
	} else {
		overlay(l.gomod.real, l.gomod.dir, boxGoMod)
		if fi, err := os.Stat(filepath.Join(l.gomod.real, "cache", "vcs")); err == nil && fi.IsDir() {
			// Clones of private modules keep their address, with any password.
			a = append(a, "--tmpfs", boxGoMod+"/cache/vcs")
		}
	}
	for _, m := range append(append([]mount(nil), l.ro...), l.extraRO...) {
		a = append(a, "--ro-bind", m.src, m.dst)
	}
	overlay(l.turn.Project, l.dir, l.turn.Project)
	for _, h := range l.hidden() {
		if h.dir {
			a = append(a, "--tmpfs", h.path)
		} else {
			a = append(a, "--ro-bind", in("etc/empty"), h.path)
		}
	}
	if c.ReadOnly {
		a = append(a, "--remount-ro", l.turn.Project)
	}
	path, extra := l.path, l.env
	if l.git != nil {
		path, extra = systemBin, l.git.env()
		if l.git.ignore != "" {
			a = append(a, "--ro-bind", l.git.ignore, boxIgnore)
		}
	}
	// The variables are set inside the box. Given to bubblewrap itself they
	// would also act on the programs that run outside it.
	a = append(a, "--clearenv")
	for _, kv := range boxEnv(os.Environ(), path, extra, l.turn, c.Network) {
		k, v, _ := strings.Cut(kv, "=")
		a = append(a, "--setenv", k, v)
	}
	return append(a, "--chdir", c.Dir, "--", l.e.tools.bash, "-o", "pipefail", "-c", c.Line)
}

type hiddenPath struct {
	path string
	dir  bool
}

// hidden returns the Hide paths that lie inside the project.
func (l *layer) hidden() []hiddenPath {
	if l.git != nil {
		return nil // git would commit them as empty files
	}
	var out []hiddenPath
	for _, h := range l.turn.Hide {
		if !filepath.IsAbs(h) {
			h = filepath.Join(l.turn.Project, h)
		}
		p, err := filepath.EvalSymlinks(h)
		if err != nil || p == l.turn.Project || !contains(l.turn.Project, p) {
			continue
		}
		if fi, err := os.Stat(p); err == nil {
			out = append(out, hiddenPath{p, fi.IsDir()})
		}
	}
	return out
}

// unshareScript mounts the overlays in an outer user namespace, for a
// bubblewrap without --overlay. Every path that could hold a comma or a colon
// is bound to a fixed name first. bubblewrap then makes its own user
// namespace, so the command does not keep the capabilities of this one.
const unshareScript = `set -e
mount=$1; shift
layer() { cd "$1"; "$mount" --rbind "$2" lower; "$mount" -t overlay overlay -o lowerdir=lower,upperdir=up,workdir=work,userxattr view; }
layer "$1" "$2"
[ -z "$3" ] || layer "$4" "$3"
cd /
shift 4
exec "$@"`

func (l *layer) start(ctx context.Context, c Command) (Outcome, error) {
	bin, args := l.e.tools.bwrap, l.args(c)
	if l.method == methodUnshare {
		args = append([]string{"--user", "--map-root-user", "--mount", "--", l.e.tools.sh, "-c", unshareScript, "sh", l.e.tools.mount,
			l.dir, l.turn.Project, l.gomod.real, l.gomod.dir, bin}, args...)
		bin = l.e.tools.unshare
	}
	var fds pipes
	defer fds.close()
	status, block, filter, output := fds.pipe(), fds.pipe(), fds.pipe(), fds.pipe()
	if fds.err != nil {
		return Outcome{}, fds.err
	}
	if _, err := filter.w.Write(l.e.tools.seccomp); err != nil {
		return Outcome{}, err
	}
	filter.w.Close()

	cmd := exec.Command(bin, args...)
	// --clearenv is not enough: the box can read the environment bubblewrap
	// itself was started with.
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.Dir = "/"
	head := &headWriter{out: c.Out}
	cmd.Stdout, cmd.Stderr = output.w, output.w
	cmd.ExtraFiles = []*os.File{status.w, block.r, filter.r}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		return Outcome{}, fmt.Errorf("%w: %v", ErrNotStarted, err)
	}
	out := pump(output.r, head)
	output.w.Close()
	status.w.Close()
	block.r.Close()
	filter.r.Close()

	var mu sync.Mutex
	pidfd, killed, reaped, released := -1, false, false, false
	kill := func() {
		mu.Lock()
		defer mu.Unlock()
		killed = true
		if pidfd >= 0 {
			// The first process of the namespace takes all others with it.
			_ = unix.PidfdSendSignal(pidfd, unix.SIGKILL, nil, 0)
		}
		if !reaped {
			_ = unix.Kill(-cmd.Process.Pid, unix.SIGKILL)
		}
	}
	stop := context.AfterFunc(ctx, kill)
	defer stop()

	// The box waits on the block pipe until its first process can be watched.
	started := make(chan bool, 1)
	go func() {
		var first struct {
			Child int `json:"child-pid"`
		}
		var last struct {
			Exit *int `json:"exit-code"`
		}
		dec := json.NewDecoder(status.r)
		if dec.Decode(&first) == nil && first.Child > 0 {
			fd, err := unix.PidfdOpen(first.Child, 0)
			mu.Lock()
			if err == nil {
				pidfd = fd
			}
			ok := err == nil && !killed
			released = ok
			mu.Unlock()
			if ok {
				_, _ = block.w.Write([]byte{1})
			} else {
				kill()
			}
		}
		block.w.Close()
		_ = dec.Decode(&last)
		started <- last.Exit != nil
	}()
	waitErr := cmd.Wait()
	// bubblewrap is gone. The box should be too, but a process in it can have
	// switched the kernel's parent-death signal off.
	mu.Lock()
	reaped = true
	mu.Unlock()
	kill()
	ran := <-started
	mu.Lock()
	fd := pidfd
	pidfd = -1
	mu.Unlock()
	dead := true
	if fd >= 0 {
		dead = waitDead(fd, deathWait)
		unix.Close(fd)
	}
	cut := out.finish(outputWait)
	if !dead {
		l.gone = true
		return Outcome{}, fmt.Errorf("%w: a process could not be stopped", ErrLayerGone)
	}
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.Canceled) {
			l.gone = true
		}
		return Outcome{ExitCode: -1, OutputCut: cut}, err
	}
	if !ran {
		if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); released && ok && ws.Signaled() {
			return Outcome{ExitCode: -1, OutputCut: cut}, ErrKilled
		}
		return Outcome{}, fmt.Errorf("%w: %s", ErrNotStarted, firstLine([]byte(head.text()), waitErr))
	}
	return Outcome{ExitCode: cmd.ProcessState.ExitCode(), OutputCut: cut}, nil
}

// waitDead waits until the first process of the box is gone. The kernel marks
// it so only after it has killed and reaped every other process in the box,
// which bubblewrap's own exit does not promise.
func waitDead(pidfd int, limit time.Duration) bool {
	end := time.Now().Add(limit)
	for {
		left := time.Until(end)
		if left <= 0 {
			return false
		}
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(pidfd), Events: unix.POLLIN}}, int(left.Milliseconds())+1)
		if n > 0 {
			return true
		}
		if err != nil && !errors.Is(err, unix.EINTR) {
			return false
		}
	}
}

// pipes closes every descriptor it opened, once.
type pipes struct {
	all []*os.File
	err error
}

type pipePair struct{ r, w *os.File }

func (p *pipes) pipe() pipePair {
	r, w, err := os.Pipe()
	if err != nil {
		p.err = err
		return pipePair{}
	}
	p.all = append(p.all, r, w)
	return pipePair{r, w}
}

func (p *pipes) close() {
	for _, f := range p.all {
		f.Close()
	}
}

// headWriter passes output on and keeps its start for an error message.
type headWriter struct {
	out  interface{ Write([]byte) (int, error) }
	mu   sync.Mutex
	head strings.Builder
}

func (h *headWriter) Write(p []byte) (int, error) {
	h.mu.Lock()
	if room := 2048 - h.head.Len(); room > 0 {
		h.head.Write(p[:min(room, len(p))])
	}
	h.mu.Unlock()
	if h.out == nil {
		return len(p), nil
	}
	return h.out.Write(p)
}

func (h *headWriter) text() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.head.String()
}
