package sandbox

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/safety"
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
//	dir/view              mount point of the unshare method
//	dir/low1              its bound project folder
//	dir/tmp, dir/home     /tmp and the home folder of the box
//	dir/cache, dir/gomod        what offline commands add to the caches
//	dir/netcache, dir/netgomod  what network commands add to them
//	dir/etc    generated passwd and group files, and one empty file
type layer struct {
	e      *engine
	turn   Turn
	method string
	dir    string
	locks  []*os.File
	ro     []mount
	path   []string
	env    []string
	// extraRO is one more read-only mount, for the attack tests.
	extraRO []mount
	// probe is set in the layer of the self test. It starts also when little
	// memory is free: the answer about the sandbox must not depend on that.
	probe bool

	// network is set in a layer that holds one command with network. above is
	// the turn's layer.
	network bool
	above   *layer
	// lent are the files that this one command got from the turn's layer. work
	// are those of them that hold the turn's own work, and workNodes the files
	// that were made for them here.
	lent, work map[string]bool
	workNodes  map[uint64]bool
	// recheck is set in a layer that runs a check of that layer again.
	recheck *layer
	// The caches, see openCaches. own is "" when another layer has it.
	cache, gomod, netCache, netGomod    overlay
	own, shared, gomodShared, gomodReal string
	usedNetwork                         bool
	// wipe lists caches that grew too large. cachesDue is when to measure them
	// again.
	wipe      []string
	cachesDue time.Time

	// git is set in a layer that runs only git.
	git *gitBox
	// gitTops are the git folders of the project, see cleanGit. cleaned are the
	// versions of their files that it has looked at.
	gitTops  []string
	gitFound bool
	cleaned  map[string]cleanFile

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
	// brought are the staged files, links and deletions that a command with
	// network left, as it left them.
	brought map[string]origin
	// installs are the plain installs of the turn, as the user saw them.
	// restored says that this layer began with a saved copy.
	installs []installRun
	restored bool
	// tracked are the folders of askTracked, and whether git tracks a file in
	// them. reports are those that hold a report about test coverage.
	tracked, reports map[string]bool
	// ran are the commands that could write, for Built.Command.
	ran []ranCommand
	// foreign are files that a command with network left, wherever they are now,
	// and those of a saved copy, whose origin nobody knows.
	foreign map[node]bool
	// built remembers what builtFolder found in a folder.
	built map[string]builtFound
	// through remembers what lookThrough found in a folder.
	through map[string]through
	// offered says that Preview was called: a report about test coverage is an
	// Extra then, and not a tool cache.
	offered bool
	// settled are the staged paths and folders after the last command, see
	// settleNew.
	settled map[string]bool
	// named are files that a file tool wrote, see Stage.
	named map[string]bool
	// folders are new folders of recheck's project, each an overlay of its own.
	folders []overlay
	// staleWork says the upper folder was edited since the last command.
	staleWork bool
	// sharedReady says that the shared files are in the folder "shared".
	sharedReady bool
}

func (e *engine) open(ctx context.Context, t Turn, method, state string, network bool) (*layer, error) {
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
	l := &layer{e: e, turn: t, method: method, dir: dir, network: network, mu: make(ctxLock, 1), base: map[string]fingerprint{}, mirror: map[string]bool{}, brought: map[string]origin{}, foreign: map[node]bool{}, built: map[string]builtFound{}, through: map[string]through{}, named: map[string]bool{}}
	if l.turn.Since.IsZero() {
		l.turn.Since = time.Now()
	}
	fail := func(err error) (*layer, error) {
		_ = l.Close()
		return nil, err
	}
	lock, err := tryLock(filepath.Join(dir, "lock"))
	if err != nil {
		return fail(err)
	}
	l.locks = append(l.locks, lock)
	for _, d := range append([]string{"tmp", "home", "etc", "clean"}, overlayParts...) {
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
		"hosts":  boxHosts(),
		"empty":  "",
	} {
		if err := os.WriteFile(filepath.Join(dir, "etc", name), []byte(text), 0o444); err != nil {
			return fail(err)
		}
	}
	if err := l.openCaches(state); err != nil {
		return fail(err)
	}
	l.ro, l.path, l.env = userTools(e.home, os.Getenv("PATH"))
	return l, nil
}

// tryLock takes the lock of a file or fails with EWOULDBLOCK.
func tryLock(p string) (*os.File, error) { return lockFile(p, unix.LOCK_EX) }

func lockFile(p string, how int) (*os.File, error) {
	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE|unix.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err = unix.Flock(int(f.Fd()), how|unix.LOCK_NB)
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

// release ends a lock at once. A program that starts at this moment holds a copy
// of every open file for an instant, so closing alone can leave the lock taken.
func release(f *os.File) {
	_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
	_ = f.Close()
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
		release(lock)
	}
}

func (l *layer) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gone = true
	l.index.stop()
	err := l.keepCaches()
	err = errors.Join(err, removeTree(l.dir))
	for _, dir := range l.wipe {
		if dir == l.shared {
			lock, lockErr := tryLock(l.shared + ".lock")
			if lockErr != nil {
				continue // another Konsolai uses it
			}
			defer release(lock)
		}
		err = errors.Join(err, removeTree(dir))
	}
	for _, f := range l.locks {
		release(f)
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
	for name := range c.Programs {
		if name != filepath.Base(name) || strings.HasPrefix(name, ".") || c.Network {
			return Outcome{}, fmt.Errorf("sandbox: %q cannot be shown to this command", name)
		}
	}
	if err := l.fingerprintPlan(); err != nil {
		return Outcome{}, err
	}
	// Data can reach the disk after the command that wrote it.
	if !l.network {
		if why := l.overLimit(0); why != "" {
			l.gone = true
			return Outcome{}, fmt.Errorf("%w: %s", ErrDiskLimit, why)
		}
	}
	started, err := l.clock()
	if err != nil {
		return Outcome{}, err
	}
	if !c.ReadOnly {
		l.ran = append(l.ran, ranCommand{line: cmp.Or(c.Shown, c.Line), started: started, network: c.Network})
	}
	if c.Network && !l.network {
		return l.runNetwork(ctx, c)
	}
	if l.index == nil && !c.ReadOnly {
		index, err := l.startIndex()
		if err != nil {
			return Outcome{}, err
		}
		l.index = index
	}
	if err := l.cleanGit(); err != nil {
		return Outcome{}, fmt.Errorf("sandbox: the settings of git could not be cleaned: %w", err)
	}
	if err := l.writeShared(ctx, c); err != nil {
		return Outcome{}, fmt.Errorf("sandbox: the shared files could not be read: %w", err)
	}
	type result struct {
		out Outcome
		err error
	}
	done := make(chan result, 1)
	go func() {
		// The kernel kills the box when the thread that started it ends, so
		// this goroutine keeps its thread until the box is gone. It never
		// gives the thread back: closeDesktop changes it for good.
		runtime.LockOSThread()
		out, err := l.start(ctx, c)
		done <- result{out, err}
	}()
	r := <-done
	if !l.gone && !c.ReadOnly && !l.network && l.git == nil && l.recheck == nil {
		l.settleNew(context.WithoutCancel(ctx), started)
	}
	return r.out, r.err
}

// showsShared reports whether a command sees the shared files. One with network
// could send them away without the question that a remote model needs.
func (l *layer) showsShared(c Command) bool {
	return l.turn.Shared != nil && !c.Network && !l.network && l.git == nil && l.recheck == nil
}

// writeShared puts the shared files into the layer before the first command that
// sees them.
func (l *layer) writeShared(ctx context.Context, c Command) error {
	if l.sharedReady || !l.showsShared(c) {
		return nil
	}
	files, err := l.turn.Shared(ctx)
	if err != nil {
		return err
	}
	dir := filepath.Join(l.dir, "shared")
	if err := removeTree(dir); err != nil { // the rest of a try that failed
		return err
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	for _, f := range files {
		if f.Name != filepath.Base(f.Name) || f.Name == "." || f.Name == ".." {
			return fmt.Errorf("%q is no file name", f.Name)
		}
		if err := os.WriteFile(filepath.Join(dir, f.Name), f.Data, 0o444); err != nil {
			return err
		}
	}
	l.sharedReady = true
	return nil
}

// options are what bubblewrap reads from descriptor 6. The other descriptors are
// the ones start passes: 3 status, 4 block, 5 seccomp.
func (l *layer) options(c Command, overlays []overlay) []string {
	a := []string{
		"--unshare-user", "--uid", strconv.Itoa(l.e.uid), "--gid", strconv.Itoa(l.e.gid),
		"--unshare-pid", "--unshare-ipc", "--unshare-uts", "--hostname", boxHost, "--new-session", "--die-with-parent", "--cap-drop", "ALL",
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
		"--ro-bind", in("etc/hosts"), "/etc/hosts", "--bind", in("tmp"), "/tmp", "--bind", in("tmp"), "/var/tmp", "--dir", "/run",
		"--bind", in("home"), boxHome)
	if l.sharedReady && l.showsShared(c) {
		a = append(a, "--ro-bind", in("shared"), SharedDir)
	}
	mountAt := func(o overlay) {
		if l.method != methodOverlay {
			a = append(a, "--bind", filepath.Join(o.dir, "view"), o.at)
			return
		}
		// bubblewrap wants the lowest folder first.
		for i := len(o.lower) - 1; i >= 0; i-- {
			a = append(a, "--overlay-src", o.lower[i])
		}
		a = append(a, "--overlay", filepath.Join(o.dir, "up"), filepath.Join(o.dir, "work"), o.at)
	}
	for _, o := range overlays {
		if len(o.lower) == 0 {
			a = append(a, "--bind", filepath.Join(o.dir, "up"), o.at)
		} else if o.at != l.turn.Project {
			mountAt(o)
		}
	}
	if l.gomodReal != "" {
		if fi, err := os.Stat(filepath.Join(l.gomodReal, "cache", "vcs")); err == nil && fi.IsDir() {
			// Clones of private modules keep their address, with any password.
			a = append(a, "--tmpfs", boxGoMod+"/cache/vcs")
		}
	}
	for _, m := range append(append([]mount(nil), l.ro...), l.extraRO...) {
		a = append(a, "--ro-bind", m.src, m.dst)
	}
	for _, name := range slices.Sorted(maps.Keys(c.Programs)) {
		a = append(a, "--ro-bind", c.Programs[name], ProgramsDir+"/"+name)
	}
	mountAt(l.projectOverlay())
	for _, o := range l.folders {
		mountAt(o)
	}
	if git := filepath.Join(l.turn.Project, ".git"); l.turn.SealGit {
		// A link is left out: it can lead to a place that the box does not have.
		if fi, err := os.Lstat(git); err == nil && fi.Mode()&os.ModeSymlink == 0 {
			a = append(a, "--ro-bind", git, git)
			// The real folder lies above the cleaned copies now, so they come again.
			for _, rel := range slices.Sorted(maps.Keys(l.cleaned)) {
				if _, copied := l.cleanAt(rel); copied && strings.HasPrefix(rel, ".git/") {
					a = append(a, "--ro-bind", l.cleanPath(rel), filepath.Join(l.turn.Project, rel))
				}
			}
		}
	}
	hidden := l.hidden()
	if c.NoEnvFiles {
		hidden = append(hidden, l.envFiles(hidden)...)
	}
	for _, h := range hidden {
		if h.dir {
			a = append(a, "--tmpfs", h.path)
		} else {
			a = append(a, "--ro-bind", in("etc/empty"), h.path)
		}
	}
	if c.ReadOnly {
		a = append(a, "--remount-ro", l.turn.Project)
	}
	path, extra, author := l.path, l.env, (*Turn)(nil)
	if l.git != nil {
		path, extra, author = systemBin, l.git.env(), &l.turn
		if l.git.ignore != "" {
			a = append(a, "--ro-bind", l.git.ignore, boxIgnore)
		}
	}
	// The variables are set inside the box. Given to bubblewrap itself they
	// would also act on the programs that run outside it.
	a = append(a, "--clearenv")
	for _, kv := range boxEnv(os.Environ(), path, extra, author, c.Network) {
		k, v, _ := strings.Cut(kv, "=")
		a = append(a, "--setenv", k, v)
	}
	return append(a, "--chdir", c.Dir)
}

func (l *layer) projectOverlay() overlay {
	lower := l.withClean("", l.turn.Project)
	at := len(lower) - 1 // above the project's own folder
	return overlay{lower: slices.Insert(lower, at, l.packages(sharedProject)...), dir: l.dir, at: l.turn.Project}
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

// envFiles returns the files with keys that a command would see in the project,
// also those that came with a loan, without those that hidden covers. A link is
// covered where it leads.
func (l *layer) envFiles(hidden []hiddenPath) (out []hiddenPath) {
	seen := map[string]bool{}
	add := func(p string) {
		covered := slices.ContainsFunc(hidden, func(h hiddenPath) bool { return h.dir && contains(h.path, p) || h.path == p })
		if !covered && !seen[p] {
			seen[p] = true
			out = append(out, hiddenPath{path: p})
		}
	}
	for _, rel := range safety.EnvFiles(l.turn.Project) {
		if kind, _, err := l.look(rel); err == nil && kind == upGone {
			continue // the command does not see it
		}
		if p, err := filepath.EvalSymlinks(filepath.Join(l.turn.Project, rel)); err == nil {
			add(p)
		}
	}
	for _, rel := range safety.EnvFiles(filepath.Join(l.dir, "up")) {
		add(filepath.Join(l.turn.Project, rel))
	}
	return out
}

// unshareScript mounts the overlays in an outer user namespace, for a
// bubblewrap without --overlay. Every path that could hold a comma or a colon
// is bound to a fixed name first. bubblewrap then makes its own user
// namespace, so the command does not keep the capabilities of this one.
//
// Its arguments are, for each overlay, the folder that holds its parts, the
// number of lower folders and their paths, the top one first; then "--" and
// the command. bubblewrap must not get the folder in OLDPWD, because the box can
// read its environment.
const unshareScript = `set -e
mount=$1; shift
while [ "$1" != -- ]; do
	cd "$1"; count=$2; shift 2; lower=; n=1
	while [ "$n" -le "$count" ]; do
		"$mount" --rbind "$1" "low$n"
		lower=${lower:+$lower:}low$n; n=$((n+1)); shift
	done
	"$mount" -t overlay overlay -o "lowerdir=$lower,upperdir=up,workdir=work,userxattr" view
done
shift; cd /; unset OLDPWD
exec "$@"`

func (l *layer) start(ctx context.Context, c Command) (Outcome, error) {
	overlays, sharedLock, err := l.mounts()
	if err != nil {
		return Outcome{}, err
	}
	if sharedLock != nil {
		defer release(sharedLock)
	}
	// The options hold the user's name, email and folders. Every program on the
	// computer can read a command line, so they go through a file in memory.
	options, err := memoryFile(l.options(c, overlays))
	if err != nil {
		return Outcome{}, err
	}
	defer options.Close()
	bin, args := l.e.tools.bwrap, []string{"--args", "6", "--", l.e.tools.bash, "-o", "pipefail", "-c", c.Line}
	if l.method == methodUnshare {
		outer := []string{"--user", "--map-root-user", "--mount", "--", l.e.tools.sh, "-c", unshareScript, "sh", l.e.tools.mount}
		for _, o := range append(append(overlays, l.projectOverlay()), l.folders...) {
			if len(o.lower) > 0 {
				outer = append(append(outer, o.dir, strconv.Itoa(len(o.lower))), o.lower...)
			}
		}
		args = append(append(outer, "--", bin), args...)
		bin = l.e.tools.unshare
	}
	if c.Network && l.e.tools.closeDesktop {
		if err := closeDesktop(); err != nil {
			return Outcome{}, fmt.Errorf("%w: %v", ErrNotStarted, err)
		}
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

	disk := l.watchDisk()
	cmd := exec.Command(bin, args...)
	// --clearenv is not enough: the box can read the environment bubblewrap
	// itself was started with.
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.Dir = "/"
	head := &headWriter{out: c.Out}
	cmd.Stdout, cmd.Stderr = output.w, output.w
	cmd.ExtraFiles = []*os.File{status.w, block.r, filter.r, options}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	var job *limits.Job
	if l.probe {
		err = cmd.Start()
	} else {
		job, err = l.e.limits.StartWithin(ctx, cmd, limits.Sandboxed, c.Memory)
	}
	var noRoom *limits.NoRoom
	switch {
	case errors.As(err, &noRoom), errors.Is(err, context.Canceled):
		return Outcome{}, err
	case err != nil:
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
	watch, endWatch := context.WithCancel(ctx)
	defer endWatch()
	tooMuch := make(chan string, 1)
	go func() {
		why := disk.run(watch)
		if why != "" {
			kill()
		}
		tooMuch <- why
	}()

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
				job.Inside(first.Child)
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
	endWatch()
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
		job.End()
		return Outcome{}, fmt.Errorf("%w: a process could not be stopped", ErrLayerGone)
	}
	stopped := job.End()
	why := <-tooMuch
	if why == "" && !errors.Is(ctx.Err(), context.Canceled) {
		why = disk.end()
	}
	if why != "" {
		l.gone = true
		return Outcome{ExitCode: -1, OutputCut: cut}, fmt.Errorf("%w: %s", ErrDiskLimit, why)
	}
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.Canceled) {
			l.gone = true
		}
		return Outcome{ExitCode: -1, OutputCut: cut}, err
	}
	if stopped != nil && (!ran || cmd.ProcessState.ExitCode() != 0) {
		return Outcome{ExitCode: -1, OutputCut: cut}, stopped
	}
	if !ran {
		if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); released && ok && ws.Signaled() {
			return Outcome{ExitCode: -1, OutputCut: cut}, ErrKilled
		}
		return Outcome{}, fmt.Errorf("%w: %s", ErrNotStarted, firstLine([]byte(head.text()), waitErr))
	}
	return Outcome{ExitCode: cmd.ProcessState.ExitCode(), OutputCut: cut}, nil
}

// memoryFile holds the options with a zero byte after each, as bwrap --args
// reads them.
func memoryFile(options []string) (*os.File, error) {
	fd, err := unix.MemfdCreate("options", unix.MFD_CLOEXEC)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "options")
	_, err = f.WriteString(strings.Join(options, "\x00") + "\x00")
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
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
