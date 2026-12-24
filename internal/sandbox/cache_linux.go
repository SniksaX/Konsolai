package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// Caches outlive a turn, so they could carry something from an offline command
// to a later one with network. There are two sets per project:
//
//	shared/   written by network commands only. Offline commands read it.
//	own/      written by offline commands only: an overlay above shared.
//
// What a network command reads was therefore written by a network command, and
// the user approved each of those.

// lastingCaches are the only folders that outlive a turn. They hold downloads
// and compiled files. Configuration, start scripts and everything unknown end
// with the turn.
var lastingCaches = []string{
	"go-build", "npm/_cacache", "yarn", "pip", "uv", "cargo/registry/index", "cargo/registry/cache", "gradle/caches/modules-2",
}

// overlayParts are the folders one overlay mount needs. low1 and up are used
// by the unshare method, which binds the lower folders to fixed names.
var overlayParts = []string{"up", "work", "view", "low1", "low2"}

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

// openCaches prepares the folders a layer needs. The layers of one project
// share them, and one overlay can be mounted once, so a second layer gets
// private folders that end with it.
func (l *layer) openCaches(state string) error {
	l.shared = filepath.Join(state, "shared")
	l.gomod = overlay{dir: filepath.Join(l.dir, "gomod"), at: boxGoMod}
	l.cache = overlay{dir: filepath.Join(l.dir, "cache"), at: boxCache}
	l.gomodReal = goModCache(l.e.home)
	l.gomodShared = filepath.Join(l.shared, "gomod")
	if l.gomodReal != "" {
		// overlayfs refuses an upper folder that was used over another lower
		// folder, so a recreated module cache gets a new one.
		var st unix.Stat_t
		if err := unix.Stat(l.gomodReal, &st); err != nil {
			return err
		}
		l.gomodShared = filepath.Join(l.shared, fmt.Sprintf("gomod-%x-%x", st.Dev, st.Ino))
	}
	if !l.turn.Throwaway && !l.network {
		own := filepath.Join(state, "own")
		lock, err := tryLock(own + ".lock")
		if err == nil {
			l.locks = append(l.locks, lock)
			l.cache.dir = own
			if err := makeOverlay(own); err != nil {
				return err
			}
			if err := prune(filepath.Join(own, "up")); err != nil {
				return err
			}
			if err := freshWork(own); err != nil {
				return err
			}
		} else if !errors.Is(err, unix.EWOULDBLOCK) {
			return err
		}
		// A crash can leave more than the lasting folders.
		if lock, err := l.lockShared(unix.LOCK_EX); err != nil {
			return err
		} else if lock != nil {
			defer lock.Close()
			if err := prune(filepath.Join(l.shared, "cache")); err != nil {
				return err
			}
		}
	}
	if err := makeOverlay(l.cache.dir); err != nil {
		return err
	}
	return makeOverlay(l.gomod.dir)
}

// lockShared locks the folders of the network commands: LOCK_EX to write,
// LOCK_SH to read. nil without an error says another Konsolai uses them.
func (l *layer) lockShared(how int) (*os.File, error) {
	for _, d := range []string{filepath.Join(l.shared, "cache"), l.gomodShared} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	if err := makeOverlay(l.gomodShared); err != nil {
		return nil, err
	}
	lock, err := lockFile(l.shared+".lock", how)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return nil, nil
	}
	return lock, err
}

// mounts lists the overlays of the next command, and the folder for the caches
// when they need none. A network command writes to the shared folders
// themselves, an offline one above them. The caller closes the lock.
func (l *layer) mounts() (list []overlay, cacheDir string, lock *os.File, err error) {
	gomod, cache := l.gomod, l.cache
	if l.gomodReal != "" {
		gomod.lower = []string{l.gomodReal}
	}
	if !l.turn.Throwaway {
		how := unix.LOCK_SH
		if l.network {
			how = unix.LOCK_EX
		}
		if lock, err = l.lockShared(how); err != nil {
			return nil, "", nil, err
		}
	}
	if lock == nil {
		// Another Konsolai is writing: this command works without the
		// downloads of earlier turns.
		return []overlay{gomod}, filepath.Join(l.cache.dir, "up"), nil, nil
	}
	if l.network {
		gomod.dir = l.gomodShared
		return []overlay{gomod}, filepath.Join(l.shared, "cache"), lock, nil
	}
	gomod.lower = append([]string{filepath.Join(l.gomodShared, "up")}, gomod.lower...)
	cache.lower = []string{filepath.Join(l.shared, "cache")}
	return []overlay{gomod, cache}, "", lock, nil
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
// command may have prepared it. What it wrote is then merged into this layer.
func (l *layer) runNetwork(ctx context.Context, c Command) (Outcome, error) {
	sub, err := l.e.open(ctx, l.turn, l.method, filepath.Dir(l.dir), true)
	if err != nil {
		return Outcome{}, err
	}
	defer sub.Close()
	sub.extraRO, sub.above = l.extraRO, l
	out, err := sub.Run(ctx, c)
	switch {
	case errors.Is(err, context.Canceled):
		l.gone = true
		return out, err
	case err != nil && !errors.Is(err, context.DeadlineExceeded):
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
		mergeErr = l.absorb(sub)
	}
	if mergeErr != nil {
		l.gone = true
		return out, fmt.Errorf("%w: the command's files could not be merged: %v", ErrLayerGone, mergeErr)
	}
	return out, err
}
