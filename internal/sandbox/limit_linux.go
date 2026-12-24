package sandbox

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

const (
	// defaultMaxBytes is the most a turn may stage.
	defaultMaxBytes = 2 << 30
	// defaultMinFree is what must stay free on the disk.
	defaultMinFree = 1 << 30
	// smallWrite is what a command may still write on a full disk.
	smallWrite        = 64 << 20
	defaultWatchEvery = 100 * time.Millisecond
)

// diskWatch measures what a command writes.
type diskWatch struct {
	l             *layer
	turn, lasting []string
	// start is the free space before the command. before is what the folders
	// then held; it counts only on a disk that is nearly full.
	start, before int64
}

// watchDisk is called before the command starts.
func (l *layer) watchDisk() *diskWatch {
	d := &diskWatch{l: l, turn: l.turnFolders()}
	d.lasting = l.lastingFolders()
	d.start, _ = freeSpace(l.dir)
	if d.start < 2*l.e.minFree {
		// Another program can be the one that fills the disk.
		d.before = d.all(0)
	}
	return d
}

// lastingFolders are the caches a command can fill that outlive the turn, with
// what the turn adds to them.
func (l *layer) lastingFolders() []string {
	shared := []string{filepath.Join(l.shared, "cache"), filepath.Join(l.gomodShared, "up")}
	up := func(o overlay) string { return filepath.Join(o.dir, "up") }
	switch {
	case l.above != nil:
		return append(shared, up(l.above.netCache), up(l.above.netGomod))
	case !l.lastingTurn():
		return shared
	}
	list := append(shared, up(l.cache), up(l.netCache), up(l.netGomod))
	if l.own != "" {
		list = append(list, filepath.Join(l.own, "up"))
	}
	return list
}

// wipeCaches lets Close empty the caches that outlive the turn.
func (l *layer) wipeCaches() {
	l.wipe = []string{l.shared}
	if l.above != nil {
		l.wipe = append(l.wipe, l.above.netCache.dir, l.above.netGomod.dir)
	} else if l.own != "" {
		l.wipe = append(l.wipe, l.own)
	}
}

func (d *diskWatch) all(blind int64) int64 {
	return folderSize(append(append([]string(nil), d.turn...), d.lasting...), blind)
}

// run returns the reason to stop the command, or "" when ctx ends first. The
// free space of the disk is cheap to ask for and says when to look at the files
// themselves.
func (d *diskWatch) run(ctx context.Context) string {
	limit := d.l.e.maxBytes
	seen, last, pause := d.start, time.Now(), 2*time.Second
	tick := time.NewTicker(d.l.e.watchEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ""
		case <-tick.C:
		}
		free, ok := freeSpace(d.l.dir)
		written := d.start - free
		due := seen-free >= limit/8 || time.Since(last) >= pause
		// Another program can free space while this one fills it, so the files
		// are also measured from time to time.
		if ok && (written > smallWrite || due) {
			if why := d.lowDisk(free); why != "" {
				return why
			}
		}
		if !due {
			continue
		}
		begin := time.Now()
		if why := d.l.tooBig(folderSize(d.turn, written)); why != "" {
			return why
		}
		if why := d.cachesTooBig(); why != "" {
			return why
		}
		seen, last = free, time.Now()
		pause = max(2*time.Second, 20*time.Since(begin))
	}
}

// end looks once more when every process of the command is gone: a fast command
// ends before the first look.
func (d *diskWatch) end() string {
	free, ok := freeSpace(d.l.dir)
	if why := d.l.overLimit(d.start - free); why != "" {
		return why
	}
	if !ok {
		return ""
	}
	// The caches can hold very many files. Without a sign of a large write they
	// are measured only as often as it costs little.
	if now := time.Now(); d.start-free > smallWrite || now.After(d.l.cachesDue) {
		if why := d.cachesTooBig(); why != "" {
			return why
		}
		d.l.cachesDue = time.Now().Add(20 * time.Since(now))
	}
	return d.lowDisk(free)
}

func (d *diskWatch) lowDisk(free int64) string {
	minFree := d.l.e.minFree
	if free >= minFree || d.all(d.before+d.start-free)-d.before <= smallWrite {
		return ""
	}
	if folderSize(d.lasting, 0) > smallWrite {
		// They outlive the turn and would keep the disk full.
		d.l.wipeCaches()
	}
	return fmt.Sprintf("less than %s is free on the disk", size(minFree))
}

func (d *diskWatch) cachesTooBig() string {
	limit := 2 * d.l.e.maxBytes
	if folderSize(d.lasting, 0) <= limit {
		return ""
	}
	d.l.wipeCaches()
	return fmt.Sprintf("the build and download caches passed %s and were emptied", size(limit))
}

// overLimit returns why the turn's own files are too much. No command runs
// meanwhile: only then can a folder that its command closed be opened.
func (l *layer) overLimit(blind int64) string {
	m := meter{quiet: true}
	n := m.folders(l.turnFolders(), blind)
	if m.deep {
		return fmt.Sprintf("folders are nested more than %d deep", maxDepth)
	}
	return l.tooBig(n)
}

func (l *layer) tooBig(n int64) string {
	if n <= l.e.maxBytes {
		return ""
	}
	return fmt.Sprintf("the turn staged more than %s", size(l.e.maxBytes))
}

func (l *layer) turnFolders() []string {
	dirs := l.written()
	if l.above != nil {
		dirs = append(dirs, l.above.written()...)
	}
	return dirs
}

// written lists the folders of this layer that a command can write to.
// overlayfs' own scratch folder is left out: nobody can read it.
func (l *layer) written() []string {
	var out []string
	for _, d := range []string{"up", "tmp", "home", "gomod/up"} {
		out = append(out, filepath.Join(l.dir, d))
	}
	if !l.lastingTurn() {
		out = append(out, filepath.Join(l.dir, "cache/up"))
	}
	return out
}

func size(n int64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%d GB", n>>30)
	}
	return fmt.Sprintf("%d MB", n>>20)
}

func freeSpace(dir string) (int64, bool) {
	var st unix.Statfs_t
	if unix.Statfs(dir, &st) != nil {
		return 0, false
	}
	return int64(st.Bavail) * int64(st.Bsize), true
}

// folderSize adds up what the files occupy. The command is still running, so
// no path is used twice and no link is followed. When a part cannot be read,
// the answer is at least blind.
func folderSize(dirs []string, blind int64) int64 {
	return (&meter{}).folders(dirs, blind)
}

const maxDepth = 300

type meter struct {
	// quiet says that no other process uses the folders. One that is closed to
	// its owner is then opened for the moment.
	quiet bool
	// hidden says that a part could not be read, deep that it is nested too
	// deep.
	hidden, deep bool
	linked       map[[2]uint64]bool
}

func (m *meter) folders(dirs []string, blind int64) (total int64) {
	for _, d := range dirs {
		var st unix.Stat_t
		if err := unix.Lstat(d, &st); err != nil {
			m.failed(err)
			continue
		}
		total += m.folder(unix.AT_FDCWD, d, st.Mode, 0)
	}
	if m.hidden {
		total = max(total, blind)
	}
	return total
}

func (m *meter) failed(err error) {
	// A running command removes files at any time.
	m.hidden = m.hidden || err != unix.ENOENT
}

func (m *meter) folder(parent int, name string, mode uint32, depth int) (total int64) {
	if depth > maxDepth {
		m.hidden, m.deep = true, true
		return 0
	}
	if m.quiet && mode&0o500 != 0o500 && mode&unix.S_IFMT == unix.S_IFDIR {
		if unix.Fchmodat(parent, name, mode&0o7777|0o500, 0) == nil {
			defer unix.Fchmodat(parent, name, mode&0o7777, 0)
		}
	}
	fd, err := unix.Openat(parent, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		m.failed(err)
		return 0
	}
	dir := os.NewFile(uintptr(fd), "")
	defer dir.Close()
	for {
		names, err := dir.Readdirnames(512)
		for _, name := range names {
			var st unix.Stat_t
			if err := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
				m.failed(err)
				continue
			}
			// An empty file needs an entry too.
			total += 512
			if st.Mode&unix.S_IFMT == unix.S_IFDIR {
				total += st.Blocks*512 + m.folder(fd, name, st.Mode, depth+1)
			} else if st.Nlink < 2 || m.first(&st) {
				total += st.Blocks * 512
			}
		}
		if err != nil {
			if err != io.EOF {
				m.hidden = true
			}
			return total
		}
	}
}

// first reports whether this is the first name of a file with several.
func (m *meter) first(st *unix.Stat_t) bool {
	id := [2]uint64{uint64(st.Dev), st.Ino}
	if m.linked[id] {
		return false
	}
	if m.linked == nil {
		m.linked = map[[2]uint64]bool{}
	}
	m.linked[id] = true
	return true
}
