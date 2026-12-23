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
	smallWrite = 64 << 20
	watchEvery = 100 * time.Millisecond
)

// watchDisk returns the reason to stop the command, or "" when ctx ends first.
// The free space of the disk is cheap to ask for and says when to look at the
// files themselves.
func (l *layer) watchDisk(ctx context.Context) string {
	turn := l.written()
	if l.above != nil {
		turn = append(turn, l.above.written()...)
	}
	lasting := []string{filepath.Join(l.shared, "cache"), filepath.Join(l.gomodShared, "up")}
	if filepath.Dir(l.cache.dir) != l.dir {
		lasting = append(lasting, filepath.Join(l.cache.dir, "up"))
	}
	limit, minFree := l.e.maxBytes, l.e.minFree
	start, _ := freeSpace(l.dir)
	all := append(append([]string(nil), turn...), lasting...)
	before := int64(0)
	if start < 2*minFree {
		// Another program can be the one that fills the disk.
		before = folderSize(all, 0)
	}
	seen, last, pause := start, time.Now(), 2*time.Second
	tick := time.NewTicker(watchEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ""
		case <-tick.C:
		}
		free, ok := freeSpace(l.dir)
		written := start - free
		due := seen-free >= limit/8 || time.Since(last) >= pause
		// Another program can free space while this one fills it, so the files
		// are also measured from time to time.
		if ok && free < minFree && (written > smallWrite || due) && folderSize(all, before+written)-before > smallWrite {
			if folderSize(lasting, 0) > smallWrite {
				// They outlive the turn and would keep the disk full.
				l.wipe = []string{l.shared, l.cache.dir}
			}
			return fmt.Sprintf("less than %s is free on the disk", size(minFree))
		}
		if !due {
			continue
		}
		begin := time.Now()
		if n := folderSize(turn, written); n > limit {
			return fmt.Sprintf("the turn staged more than %s", size(limit))
		}
		if n := folderSize(lasting, 0); n > 2*limit {
			l.wipe = []string{l.shared, l.cache.dir}
			return fmt.Sprintf("the build and download caches passed %s and were emptied", size(2*limit))
		}
		seen, last = free, time.Now()
		pause = max(2*time.Second, 20*time.Since(begin))
	}
}

// written lists the folders of this layer that a command can write to.
// overlayfs' own scratch folder is left out: nobody can read it.
func (l *layer) written() []string {
	var out []string
	for _, d := range []string{"up", "tmp", "home", "cache/up", "gomod/up"} {
		out = append(out, filepath.Join(l.dir, d))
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
func folderSize(dirs []string, blind int64) (total int64) {
	hidden := false
	for _, d := range dirs {
		fd, err := unix.Open(d, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			continue
		}
		total += treeSize(fd, 0, &hidden)
	}
	if hidden {
		total = max(total, blind)
	}
	return total
}

// treeSize takes over fd.
func treeSize(fd, depth int, hidden *bool) (total int64) {
	dir := os.NewFile(uintptr(fd), "")
	defer dir.Close()
	for {
		names, err := dir.Readdirnames(512)
		for _, name := range names {
			var st unix.Stat_t
			if unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW) != nil {
				continue
			}
			// An empty file needs an entry too.
			total += st.Blocks*512 + 512
			if st.Mode&unix.S_IFMT != unix.S_IFDIR {
				continue
			}
			sub, err := unix.Openat(fd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			if err != nil || depth > 200 {
				*hidden = true
				if err == nil {
					unix.Close(sub)
				}
				continue
			}
			total += treeSize(sub, depth+1, hidden)
		}
		if err != nil {
			if err != io.EOF {
				*hidden = true
			}
			return total
		}
	}
}
