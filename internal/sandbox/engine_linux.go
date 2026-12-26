package sandbox

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/SniksaX/Konsolai/internal/limits"
)

const (
	methodOverlay = "overlay"
	methodUnshare = "unshare"
)

// systemBin holds the only folders the engine starts its own programs from.
var systemBin = []string{"/usr/bin", "/bin", "/usr/local/bin"}

// Options configures New.
type Options struct {
	// Dir holds the staging layers and the private caches. "" is
	// konsolai/sandbox in the user's cache folder.
	Dir string
	// Home is the user's real home folder. "" asks the system.
	Home string
	// Limits is the memory limit of the commands. nil is that of the process.
	Limits *limits.Group
}

type engine struct {
	base, home string
	uid, gid   int
	// methods is the order to probe; tests narrow it.
	methods []string
	// maxBytes is the most a turn may stage; minFree is what must stay free on
	// the disk.
	maxBytes, minFree int64
	// watchEvery is the time between two looks at the disk.
	watchEvery time.Duration
	// bwrapPath replaces the lookup in tests.
	bwrapPath string
	limits    *limits.Group

	once   sync.Once
	status Status
	tools  toolset
}

// toolset is what the probe found.
type toolset struct {
	bwrap, unshare, sh, mount, bash string
	disableUserns                   bool
	// closeDesktop says that Landlock can close abstract sockets.
	closeDesktop bool
	seccomp      []byte
}

// New returns the bubblewrap engine. It touches nothing until it is used.
func New(o Options) Engine { return newEngine(o) }

func newEngine(o Options) *engine {
	e := &engine{base: o.Dir, home: o.Home, uid: os.Getuid(), gid: os.Getgid(),
		methods: []string{methodOverlay, methodUnshare}, maxBytes: defaultMaxBytes, minFree: defaultMinFree,
		watchEvery: defaultWatchEvery, limits: o.Limits}
	if e.limits == nil {
		e.limits = limits.Shared()
	}
	if e.home == "" {
		e.home, _ = os.UserHomeDir()
	}
	if e.base == "" {
		if dir, err := os.UserCacheDir(); err == nil {
			e.base = filepath.Join(dir, "konsolai", "sandbox")
		}
	}
	return e
}

func (e *engine) Status(ctx context.Context) Status {
	e.once.Do(func() {
		// The answer is remembered, so a cancelled caller must not decide it.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		e.status = e.probe(ctx)
		if e.status.State == Unavailable && inContainer() {
			e.status.State = Container
		}
	})
	return e.status
}

func (e *engine) probe(ctx context.Context) Status {
	no := func(reason, fix string) Status {
		return Status{State: Unavailable, Reason: reason, Fix: fix}
	}
	if e.uid == 0 {
		return no("Konsolai runs as root", "run Konsolai as a normal user")
	}
	if e.base == "" || e.home == "" {
		return no("the home or cache folder is unknown", "set HOME")
	}
	e.tools = toolset{unshare: systemTool("unshare"), sh: systemTool("sh"), mount: systemTool("mount"), bash: systemTool("bash"), seccomp: callFilter(), closeDesktop: canCloseDesktop()}
	if e.tools.bwrap = e.bwrapPath; e.tools.bwrap == "" {
		e.tools.bwrap = systemTool("bwrap")
	}
	if e.tools.bwrap == "" {
		return no("bubblewrap is not installed", "install the bubblewrap package, then start Konsolai again")
	}
	if e.tools.bash == "" {
		return no("bash is not installed in a system folder", "install bash")
	}
	if e.tools.seccomp == nil {
		return no("this processor type is not supported", "")
	}
	help, err := exec.CommandContext(ctx, e.tools.bwrap, "--help").CombinedOutput()
	if err != nil {
		return no("bubblewrap does not start: "+firstLine(help, err), "reinstall the bubblewrap package")
	}
	for _, opt := range []string{"--args", "--json-status-fd", "--block-fd", "--seccomp", "--cap-drop"} {
		if !bytes.Contains(help, []byte(opt)) {
			return no("this bubblewrap is too old: it lacks "+opt, "install a newer bubblewrap")
		}
	}
	e.tools.disableUserns = bytes.Contains(help, []byte("--disable-userns"))
	if err := os.MkdirAll(e.base, 0o700); err != nil {
		return no("the cache folder cannot be created: "+err.Error(), "make it writable, or set XDG_CACHE_HOME")
	}
	if e.base, err = filepath.EvalSymlinks(e.base); err != nil {
		return no("the cache folder cannot be read: "+err.Error(), "")
	}
	probes, err := e.probeFolder(ctx)
	if err != nil {
		return no("the cache folder is not writable: "+err.Error(), "make it writable, or set XDG_CACHE_HOME")
	}
	defer probes.close()
	var failed []string
	for _, m := range e.methods {
		if m == methodOverlay && !bytes.Contains(help, []byte("--overlay ")) {
			failed = append(failed, m+": needs a newer bubblewrap")
			continue
		}
		if m == methodUnshare && (e.tools.unshare == "" || e.tools.sh == "" || e.tools.mount == "") {
			failed = append(failed, m+": unshare or mount is not installed")
			continue
		}
		if err := e.selfTest(ctx, m, filepath.Join(probes.dir, m)); err != nil {
			failed = append(failed, m+": "+err.Error())
			continue
		}
		return Status{State: Active, Method: m, Desktop: !e.tools.closeDesktop}
	}
	if sysctl("kernel/apparmor_restrict_unprivileged_userns") == "1" {
		program, _ := os.Executable()
		return no("AppArmor on this system blocks bubblewrap", appArmorFix(program))
	}
	return no(strings.Join(failed, "; "), usernsFix())
}

// plainPath is a path that needs no quotes in a shell or in an AppArmor rule.
var plainPath = regexp.MustCompile(`^/[A-Za-z0-9_./+-]+$`)

// appArmorFix is one command that lets only this program, and what it starts,
// make a sandbox. The rule stays after a reboot and an update of Konsolai.
func appArmorFix(program string) string {
	const run = "run this, then start Konsolai again: "
	if !plainPath.MatchString(program) {
		return run + "sudo sysctl kernel.apparmor_restrict_unprivileged_userns=0"
	}
	return run + `printf 'abi <abi/4.0>,\nprofile konsolai ` + program + ` flags=(unconfined) { userns, }\n' | sudo tee /etc/apparmor.d/konsolai && sudo apparmor_parser -r /etc/apparmor.d/konsolai`
}

// usernsFix names the setting that most likely blocks the box.
func usernsFix() string {
	if sysctl("kernel/unprivileged_userns_clone") == "0" {
		return "user namespaces are off: sudo sysctl kernel.unprivileged_userns_clone=1"
	}
	if sysctl("user/max_user_namespaces") == "0" {
		return "user namespaces are off: sudo sysctl user.max_user_namespaces=10000"
	}
	return "check that unprivileged user namespaces and overlayfs work (Linux 5.11 or later)"
}

func sysctl(name string) string {
	b, err := os.ReadFile("/proc/sys/" + name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// inContainer looks for markers only root can create, so a program running as
// the user cannot pretend to be in a container.
func inContainer() bool {
	for _, p := range []string{"/.dockerenv", "/run/.containerenv", "/etc/konsolai-container"} {
		if ownedByRoot(p) {
			return true
		}
	}
	return false
}

func ownedByRoot(p string) bool {
	var st unix.Stat_t
	return unix.Lstat(p, &st) == nil && st.Uid == 0
}

// SystemTool returns the path of a program in the system folders that only
// root can change, or "".
func SystemTool(name string) string { return systemTool(name) }

// systemTool finds a program in the system folders. The user's PATH is not
// used: a file there must not become the sandbox.
func systemTool(name string) string {
	for _, dir := range systemBin {
		p, err := filepath.EvalSymlinks(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		var st unix.Stat_t
		if unix.Stat(p, &st) != nil || st.Uid != 0 || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&0o111 == 0 || st.Mode&0o022 != 0 {
			continue
		}
		// busybox and coreutils choose the program by the name it is run as.
		return filepath.Join(dir, name)
	}
	return ""
}

type probeFolder struct {
	dir  string
	lock *os.File
}

func (p probeFolder) close() {
	_ = removeTree(p.dir)
	release(p.lock)
}

// probeFolder creates the folder for the self tests and removes the ones a
// crash left.
func (e *engine) probeFolder(ctx context.Context) (probeFolder, error) {
	gate, err := waitLock(ctx, filepath.Join(e.base, "gate"))
	if err != nil {
		return probeFolder{}, err
	}
	defer gate.Close()
	sweep(e.base, "probe-")
	dir, err := os.MkdirTemp(e.base, "probe-")
	if err != nil {
		return probeFolder{}, err
	}
	lock, err := tryLock(filepath.Join(dir, "lock"))
	if err != nil {
		_ = removeTree(dir)
		return probeFolder{}, err
	}
	return probeFolder{dir, lock}, nil
}

// selfTest starts a real box and attacks it. A method that lets a read-only
// mount be written, keeps a capability, runs without the system call filter
// or reaches the network is not used.
func (e *engine) selfTest(ctx context.Context, method, dir string) error {
	project, ro := filepath.Join(dir, "project"), filepath.Join(dir, "ro")
	for _, d := range []string{project, ro} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(d, "f"), []byte("real\n"), 0o600); err != nil {
			return err
		}
	}
	l, err := e.open(ctx, Turn{Project: project, Throwaway: true}, method, filepath.Join(dir, "state"), false)
	if err != nil {
		return err
	}
	defer l.Close()
	l.extraRO = []mount{{ro, "/box/ro"}}
	l.probe = true
	var out bytes.Buffer
	const attack = `mount -o remount,bind,rw /box/ro; echo bad > /box/ro/f; echo staged > f
while read -r k v; do case $k in CapEff:) echo "cap=$v";; Seccomp_filters:) echo "filters=$v";; esac; done < /proc/self/status
while read -r dev _; do case $dev in lo:|Inter-*|face*) ;; *) echo "net=$dev";; esac; done < /proc/net/dev
echo done`
	if _, err := l.Run(ctx, Command{Line: attack, Out: &out}); err != nil {
		return fmt.Errorf("%w: %s", err, firstLine(out.Bytes(), nil))
	}
	got := out.String()
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	if !strings.Contains(got, "done\n") {
		return errors.New("the test command did not finish")
	}
	// Every hole is named: which one shows first depends on the machine.
	var holes []string
	for _, h := range []struct {
		open bool
		what string
	}{
		{read(filepath.Join(ro, "f")) != "real\n", "a command can make a read-only folder writable"},
		{!strings.Contains(got, "cap=0000000000000000\n"), "a command keeps capabilities"},
		{numberAfter(got, "filters=") <= numberAfter(read("/proc/self/status"), "Seccomp_filters:"), "the system call filter is not applied"},
		{strings.Contains(got, "net="), "a command can see the network"},
		{read(filepath.Join(project, "f")) != "real\n", "a command writes to the project directly"},
	} {
		if h.open {
			holes = append(holes, h.what)
		}
	}
	if holes != nil {
		return errors.New("unsafe: " + strings.Join(holes, ", "))
	}
	if read(filepath.Join(l.dir, "up", "f")) != "staged\n" {
		return errors.New("the staging layer does not hold the writes")
	}
	// Landlock and bubblewrap must also work together.
	if e.tools.closeDesktop {
		if _, err := l.Run(ctx, Command{Line: "true", Network: true}); err != nil {
			e.tools.closeDesktop = false
		}
	}
	return nil
}

// numberAfter reads the number behind key, or 0.
func numberAfter(text, key string) int {
	_, rest, _ := strings.Cut(text, key)
	line, _, _ := strings.Cut(rest, "\n")
	n, _ := strconv.Atoi(strings.TrimSpace(line))
	return n
}

func firstLine(b []byte, err error) string {
	line, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	if line == "" && err != nil {
		return err.Error()
	}
	return line
}

func (e *engine) Open(ctx context.Context, t Turn) (Layer, error) {
	if s := e.Status(ctx); s.State != Active {
		return nil, fmt.Errorf("%w: %s", ErrUnavailable, s.Reason)
	}
	project, err := e.checkProject(t.Project)
	if err != nil {
		return nil, err
	}
	t.Project = project
	sum := sha256.Sum256([]byte(project))
	l, err := e.open(ctx, t, e.status.Method, filepath.Join(e.base, hex.EncodeToString(sum[:12])), false)
	if err != nil {
		return nil, err
	}
	return l, nil
}

func (e *engine) CheckProject(dir string) error {
	_, err := e.checkProject(dir)
	return err
}

// checkProject returns the physical project path, or an error when mounting it
// would show the home folder, cover a folder the box needs, or overlap the
// staging area.
func (e *engine) checkProject(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return "", fmt.Errorf("sandbox: project: %w", err)
	}
	if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("sandbox: project %s is not a folder", abs)
	}
	home := e.home
	if h, err := filepath.EvalSymlinks(home); err == nil {
		home = h
	}
	if contains(abs, home) {
		return "", fmt.Errorf("%w: it contains your home folder", ErrUnsafeProject)
	}
	for _, sys := range []string{"/usr", "/etc", "/bin", "/sbin", "/lib", "/lib64", "/tmp", "/run", "/box", "/var/tmp"} {
		if contains(abs, sys) {
			return "", fmt.Errorf("%w: it contains %s", ErrUnsafeProject, sys)
		}
	}
	for _, sys := range []string{"/proc", "/sys", "/dev", "/box", "/run/secrets"} {
		if contains(sys, abs) {
			return "", fmt.Errorf("%w: it lies in %s", ErrUnsafeProject, sys)
		}
	}
	if contains(abs, e.base) || contains(e.base, abs) {
		return "", fmt.Errorf("%w: it overlaps the sandbox cache folder", ErrUnsafeProject)
	}
	return abs, nil
}

// contains reports whether p is dir or lies below it. Both are clean absolute
// paths.
func contains(dir, p string) bool {
	return dir == "/" || p == dir || strings.HasPrefix(p, dir+"/")
}

// removeTree deletes a tree the engine created. A command can take away the
// permissions of its own folders, so they are given back first.
func removeTree(dir string) error {
	if err := os.RemoveAll(dir); err == nil {
		return nil
	}
	if parent, err := os.Open(filepath.Dir(dir)); err == nil {
		unlock(int(parent.Fd()), filepath.Base(dir))
		parent.Close()
	}
	return os.RemoveAll(dir)
}

// unlock makes a folder and all below it accessible again. It works by
// descriptor, one level at a time, so no link is followed even if a folder is
// swapped for one meanwhile, and no path becomes too long.
func unlock(parent int, name string) {
	fd, err := unix.Openat(parent, name, unix.O_PATH|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return
	}
	self := fmt.Sprintf("/proc/self/fd/%d", fd)
	err = os.Chmod(self, 0o700)
	var dir *os.File
	if err == nil {
		dir, err = os.Open(self)
	}
	unix.Close(fd)
	if err != nil {
		return
	}
	defer dir.Close()
	list, _ := dir.ReadDir(-1)
	for _, d := range list {
		if d.IsDir() {
			unlock(int(dir.Fd()), d.Name())
		}
	}
}
