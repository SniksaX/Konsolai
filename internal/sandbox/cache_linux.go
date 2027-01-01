package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/SniksaX/Konsolai/internal/limits"
)

// Caches outlive a turn, so they could carry something from an offline command
// to a later one with network. There are two sets per project:
//
//	shared/   from network commands only. Offline commands read it.
//	own/      from offline commands only, on top of shared.
//
// What a network command reads was therefore written by a network command, and
// the user approved each of those.
//
// A turn only reads both sets. What it writes goes to its own folders, cache for
// offline and net for network commands, and moves to the two sets when the turn
// ends. So Recheck finds the caches as they were before the turn.

// lastingCaches are the only folders that outlive a turn. They hold downloads
// and compiled files. Configuration, start scripts and everything unknown end
// with the turn.
var lastingCaches = []string{
	"go-build", "npm/_cacache", "yarn", "pip", "uv", "cargo/registry/index", "cargo/registry/cache", "gradle/caches/modules-2",
}

// sharedWait is how long the end of a turn waits for another Konsolai.
const sharedWait = time.Second

// overlayParts are the folders one overlay mount needs. low1 and up are used
// by the unshare method, which binds the lower folders to fixed names.
var overlayParts = []string{"up", "work", "view", "low1", "low2", "low3", "low4"}

func makeOverlay(dir string) error {
	for _, d := range overlayParts {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return err
		}
	}
	return nil
}

// overlay is one overlay mount of a box. lower lists the read-only folders,
// the top one first.
type overlay struct {
	lower []string
	dir   string
	at    string
}

// openCaches prepares the folders a layer needs. Only one layer of a project
// may add to own.
func (l *layer) openCaches(state string) error {
	l.shared = filepath.Join(state, "shared")
	l.gomod = overlay{dir: filepath.Join(l.dir, "gomod"), at: boxGoMod}
	l.cache = overlay{dir: filepath.Join(l.dir, "cache"), at: boxCache}
	l.netGomod = overlay{dir: filepath.Join(l.dir, "netgomod"), at: boxGoMod}
	l.netCache = overlay{dir: filepath.Join(l.dir, "netcache"), at: boxCache}
	l.gomodReal = goModCache(l.e.home)
	l.gomodShared = filepath.Join(l.shared, "gomod")
	if l.gomodReal != "" {
		// Its files stand on this one module cache, so a new one gets its own.
		var st unix.Stat_t
		if err := unix.Stat(l.gomodReal, &st); err != nil {
			return err
		}
		l.gomodShared = filepath.Join(l.shared, fmt.Sprintf("gomod-%x-%x", st.Dev, st.Ino))
	}
	if l.lastingTurn() {
		own := filepath.Join(state, "own")
		lock, err := tryLock(own + ".lock")
		if err == nil {
			l.locks = append(l.locks, lock)
			if err := os.MkdirAll(filepath.Join(own, "up"), 0o700); err != nil {
				return err
			}
			if err := prune(filepath.Join(own, "up")); err != nil {
				return err
			}
			l.own = own
		} else if !errors.Is(err, unix.EWOULDBLOCK) {
			return err
		}
	}
	for _, o := range []overlay{l.cache, l.gomod, l.netCache, l.netGomod} {
		if err := makeOverlay(o.dir); err != nil {
			return err
		}
	}
	return nil
}

// lastingTurn reports a layer whose caches move to the lasting ones.
func (l *layer) lastingTurn() bool { return !l.turn.Throwaway && !l.network }

// lockShared locks the folders of the network commands: LOCK_EX to write,
// LOCK_SH to read. nil without an error says another Konsolai uses them.
func (l *layer) lockShared(how int) (*os.File, error) {
	for _, d := range []string{filepath.Join(l.shared, "cache"), filepath.Join(l.gomodShared, "up")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	lock, err := lockFile(l.shared+".lock", how)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return nil, nil
	}
	return lock, err
}

// mounts lists the overlays of the next command. The caller closes the lock.
func (l *layer) mounts() (list []overlay, lock *os.File, err error) {
	gomod, cache := l.gomod, l.cache
	from := l // whose lasting caches lie below
	switch {
	case l.above != nil:
		gomod, cache = l.above.netGomod, l.above.netCache
	case l.recheck != nil:
		from = l.recheck
	}
	up := func(dir string) string { return filepath.Join(dir, "up") }
	if l.usedNetwork {
		// A network command that passed the limit took them away.
		if err := errors.Join(makeOverlay(l.netCache.dir), makeOverlay(l.netGomod.dir)); err != nil {
			return nil, nil, err
		}
	}
	// The lent downloads came through commands with network, and so did shared.
	gomod.lower = append(gomod.lower, l.packages(sharedGomod)...)
	cache.lower = append(cache.lower, l.packages(sharedCache)...)
	if from.lastingTurn() || l.above != nil || l.turn.Downloads {
		if lock, err = l.lockShared(unix.LOCK_SH); err != nil {
			return nil, nil, err
		}
		if from == l && l.above == nil && l.lastingTurn() {
			gomod.lower = append(gomod.lower, up(l.netGomod.dir))
		}
		if from.own != "" {
			cache.lower = append(cache.lower, up(from.own))
		}
		if from == l && l.above == nil && l.lastingTurn() {
			cache.lower = append(cache.lower, up(l.netCache.dir))
		}
		// Without the lock another Konsolai is writing: this command works
		// without the downloads of earlier turns.
		if lock != nil {
			gomod.lower = append(gomod.lower, up(l.gomodShared))
			cache.lower = append(cache.lower, filepath.Join(l.shared, "cache"))
		}
	}
	if l.gomodReal != "" {
		gomod.lower = append(gomod.lower, l.gomodReal)
	}
	return []overlay{gomod, cache}, lock, nil
}

// keepCaches moves what the turn added to the caches to the lasting ones. A
// cache is only a help, so another Konsolai that uses them has the right of way.
func (l *layer) keepCaches() error {
	if !l.lastingTurn() || l.wipe != nil {
		return nil
	}
	m := merger{l: l, sub: l}
	move := func(from, to string) error { return m.join(filepath.Join(from, "up"), to, "") }
	var err error
	if l.own != "" {
		err = errors.Join(prune(filepath.Join(l.cache.dir, "up")), move(l.cache.dir, filepath.Join(l.own, "up")))
	}
	if !l.usedNetwork {
		return err
	}
	var lock *os.File
	for end := time.Now().Add(sharedWait); ; time.Sleep(20 * time.Millisecond) {
		var lockErr error
		if lock, lockErr = l.lockShared(unix.LOCK_EX); lockErr != nil {
			return errors.Join(err, lockErr)
		}
		if lock != nil || time.Now().After(end) {
			break
		}
	}
	if lock == nil {
		return err
	}
	defer release(lock)
	return errors.Join(err, prune(filepath.Join(l.netCache.dir, "up")),
		move(l.netCache.dir, filepath.Join(l.shared, "cache")), move(l.netGomod.dir, filepath.Join(l.gomodShared, "up")))
}

// lasting sorts a path below a cache folder: it outlives the turn, or it is a
// folder on the way to one that does.
func lasting(rel string) (stays, onTheWay bool) {
	for _, keep := range lastingCaches {
		if rel == keep {
			return true, false
		}
		onTheWay = onTheWay || strings.HasPrefix(keep, rel+"/")
	}
	return false, onTheWay
}

// eachPassing calls fn for everything in a cache folder that must not outlive
// the turn. No link is followed.
func eachPassing(dir, rel string, fn func(rel string) error) error {
	at := filepath.Join(dir, rel)
	if err := accessible(at); err != nil {
		return err
	}
	list, err := os.ReadDir(at)
	if err != nil {
		return err
	}
	for _, d := range list {
		r := path.Join(rel, d.Name())
		stays, onTheWay := lasting(r)
		switch {
		case d.IsDir() && stays:
		case d.IsDir() && onTheWay:
			err = eachPassing(dir, r, fn)
		default:
			err = fn(r)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func prune(dir string) error {
	return eachPassing(dir, "", func(rel string) error { return removeTree(filepath.Join(dir, rel)) })
}

// freshWork empties overlayfs' scratch folder of an upper folder that was
// edited: its index could otherwise bring a removed file back.
func freshWork(dir string) error {
	work := filepath.Join(dir, "work")
	if err := removeTree(work); err != nil {
		return err
	}
	return os.Mkdir(work, 0o700)
}

// runNetwork runs a command with network in a layer of its own over the real
// project: it sees nothing that waits in this layer, because an offline
// command may have prepared it. The exception are the files in c.Lend, which the
// user saw. What it wrote is then merged into this layer.
func (l *layer) runNetwork(ctx context.Context, c Command) (Outcome, error) {
	sub, err := l.e.open(ctx, l.turn, l.method, filepath.Dir(l.dir), true)
	if err != nil {
		return Outcome{}, err
	}
	defer sub.Close()
	sub.extraRO, sub.above = l.extraRO, l
	if l.index == nil && !c.ReadOnly {
		// Without it nobody knows what the command deleted in a folder that it
		// replaced.
		if l.index, err = l.startIndex(); err != nil {
			return Outcome{}, err
		}
	}
	if err := l.give(sub, c.Lend); err != nil {
		return Outcome{}, err
	}
	l.usedNetwork = true
	if err := errors.Join(makeOverlay(l.netCache.dir), makeOverlay(l.netGomod.dir)); err != nil {
		return Outcome{}, err
	}
	sub.gitTops, sub.gitFound = l.gitFolders(), true
	run := sub.Run
	if len(c.Git) > 0 {
		run = sub.runRemoteGit
	}
	out, err := run(ctx, c)
	var stop *limits.Stop // like a timeout: what it wrote stays
	switch {
	case errors.Is(err, context.Canceled):
		l.gone = true
		return out, err
	case err != nil && !errors.Is(err, context.DeadlineExceeded) && !errors.As(err, &stop):
		return out, err
	case c.ReadOnly:
		return out, err
	}
	lost, replaced, mergeErr := l.overwrites(sub)
	if mergeErr == nil && len(lost) > 0 {
		if err != nil {
			return out, fmt.Errorf("%w; %w", err, draftsError(lost))
		}
		return out, draftsError(lost)
	}
	out.Replaced = replaced
	if mergeErr == nil {
		var before Changes
		if before, mergeErr = l.changed(context.Background(), true); mergeErr == nil {
			mergeErr = errors.Join(l.dropRemoved(sub), l.absorb(sub))
		}
		if mergeErr == nil {
			in, dir := c.Install, ""
			if err != nil || out.ExitCode != 0 {
				in = nil // nobody knows what it left
			}
			if in != nil {
				if dir, mergeErr = filepath.Rel(l.turn.Project, in.Dir); mergeErr != nil || !filepath.IsLocal(dir) {
					in, mergeErr = nil, nil
				}
			}
			mergeErr = l.noteBrought(sub, before, in, dir)
		}
	}
	if mergeErr != nil {
		l.gone = true
		return out, fmt.Errorf("%w: the command's files could not be merged: %v", ErrLayerGone, mergeErr)
	}
	return out, err
}
