package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// Changed implements Layer.
func (l *layer) Changed(ctx context.Context) (Changes, error) {
	if err := l.mu.lock(ctx); err != nil {
		return Changes{}, err
	}
	defer l.mu.Unlock()
	if l.gone {
		return Changes{}, ErrLayerGone
	}
	return l.changed(ctx, false)
}

// settleNew notes the version of the project that each newly staged file was
// made from: the one the command found, when nobody changed it since started.
// The index is older, so without this an edit of the user between two commands
// would look like a conflict. What cannot be read keeps the index.
func (l *layer) settleNew(ctx context.Context, started int64) {
	c, _ := l.changed(ctx, true)
	for _, w := range c.List {
		if _, ok := l.base[w.Path]; ok || w.Kind == Special {
			continue
		}
		if now := l.fingerprintOf(w.Path); now.exists && now.ctim <= started {
			l.base[w.Path] = now
		}
	}
}

// changed walks the upper folder once. A file is compared with the project's
// only when both exist and have the same size. A folder that is closed to its
// owner is opened, or left out with asIs, because later commands see its mode.
func (l *layer) changed(ctx context.Context, asIs bool) (Changes, error) {
	var c Changes
	mark := sha256.New()
	var line []byte
	add := func(rel string, kind Kind) { c.List = append(c.List, Waiting{Path: rel, Kind: kind}) }
	var walk func(dir string, fresh, hiding bool) error
	walk = func(dir string, fresh, hiding bool) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		up, real := filepath.Join(l.dir, "up", dir), filepath.Join(l.turn.Project, dir)
		if fi, err := os.Lstat(up); asIs && err == nil && fi.Mode().Perm()&0o700 != 0o700 {
			return nil
		}
		if err := accessible(up); errors.Is(err, unix.ENAMETOOLONG) {
			add(path.Dir(dir), Special)
			return nil
		} else if err != nil {
			return err
		}
		if hiding = hiding || dir != "" && !fresh && opaque(up); hiding {
			fmt.Fprintf(mark, "%s\x00opaque\x00", dir)
		}
		at, err := os.Open(up)
		if errors.Is(err, unix.ENAMETOOLONG) {
			add(dir, Special)
			return nil
		}
		if err != nil {
			return err
		}
		names, err := at.Readdirnames(-1)
		if err != nil {
			at.Close()
			return err
		}
		slices.Sort(names)
		// Looking up a name in an open folder saves half of the time.
		stats := make([]unix.Stat_t, len(names))
		for i, name := range names {
			if err := unix.Fstatat(int(at.Fd()), name, &stats[i], unix.AT_SYMLINK_NOFOLLOW); err != nil {
				at.Close()
				return err
			}
		}
		at.Close()
		seen := map[string]bool{}
		for i, name := range names {
			if hiding {
				seen[name] = true
			}
			if strings.EqualFold(name, ".git") {
				continue
			}
			rel, st := name, stats[i]
			if dir != "" {
				rel = dir + "/" + name
			}
			var was unix.Stat_t
			known := !fresh && unix.Lstat(filepath.Join(real, name), &was) == nil
			kind := st.Mode & unix.S_IFMT
			if kind == unix.S_IFDIR {
				wasDir := known && was.Mode&unix.S_IFMT == unix.S_IFDIR
				if known && !wasDir {
					add(rel, Deleted)
				}
				if err := walk(rel, !wasDir, hiding && wasDir); err != nil {
					return err
				}
				continue
			}
			ctime := unix.TimespecToNsec(st.Ctim)
			if isWhiteout(&st) {
				// overlayfs uses one file for all of them.
				st.Mtim, ctime = unix.Timespec{}, 0
			}
			line = append(append(line[:0], rel...), 0)
			for _, n := range []int64{int64(st.Mode), st.Size, unix.TimespecToNsec(st.Mtim), ctime} {
				line = append(strconv.AppendInt(line, n, 10), 0)
			}
			mark.Write(line)
			switch {
			case isWhiteout(&st):
				if known {
					add(rel, Deleted)
				}
			case kind == unix.S_IFREG && !known:
				add(rel, Added)
				c.List[len(c.List)-1].Fetched = l.fetchedAt(rel, ctime)
			case kind != unix.S_IFREG && kind != unix.S_IFLNK:
				add(rel, Special)
			case known && st.Size == was.Size && sameEntry(filepath.Join(up, name), filepath.Join(real, name)):
			case kind == unix.S_IFLNK:
				add(rel, Linked)
			default:
				add(rel, Changed)
			}
		}
		if !hiding {
			return nil
		}
		old, err := os.ReadDir(real)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		for _, d := range old {
			if !seen[d.Name()] && !hasGitPart(d.Name()) {
				add(path.Join(dir, d.Name()), Deleted)
			}
		}
		return nil
	}
	err := walk("", false, false)
	c.Mark = hex.EncodeToString(mark.Sum(nil)[:12])
	return c, err
}
