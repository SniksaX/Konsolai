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
// would look like a conflict. What cannot be read keeps the index. So does what
// an earlier command staged and what lies in a folder that one replaced, deleted
// or closed: an edit of the user since then is a conflict.
func (l *layer) settleNew(ctx context.Context, started int64) {
	c, _ := l.changed(ctx, true)
	for _, w := range c.all() {
		if w.Kind == Deleted && !l.settled[w.Path] {
			l.inheritDeletion(w.Path)
		}
		if _, ok := l.base[w.Path]; ok || w.Kind == Special || covers(l.settled, w.Path) {
			continue
		}
		if now := l.fingerprintOf(w.Path); now.exists && now.ctim <= started {
			l.base[w.Path] = now
		}
		l.belowDeleted(w, l.settled, func(rel string, now fingerprint) {
			if now.ctim <= started {
				l.base[rel] = now
			}
		})
	}
	l.settled = c.paths()
}

// inheritDeletion is for a deletion that shows because a deleted folder above it
// was made again. When a command with network had deleted that folder, it did the
// same to rel.
func (l *layer) inheritDeletion(rel string) {
	for dir := path.Dir(rel); dir != "."; dir = path.Dir(dir) {
		if o, ok := l.brought[dir]; ok && !o.stamp.exists && l.settled[dir] {
			l.brought[rel] = o
			return
		}
	}
}

// belowDeleted calls note for the project's files in the folder w that a command
// deleted, when they are not the version that the layer knows. The command saw
// them all, except those that older says were staged before.
func (l *layer) belowDeleted(w Waiting, older map[string]bool, note func(rel string, now fingerprint)) {
	top := filepath.Join(l.turn.Project, w.Path)
	if fi, err := os.Lstat(top); w.Kind != Deleted || err != nil || !fi.IsDir() {
		return
	}
	_ = filepath.WalkDir(top, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel := p[len(l.turn.Project)+1:]
		if _, ok := l.base[rel]; ok || covers(older, rel) {
			return nil
		}
		if now := l.fingerprintOf(rel); now.exists && now != l.was(rel) {
			note(rel, now)
		}
		return nil
	})
}

// all are the staged paths, with those that do not differ from the project's.
func (c Changes) all() []Waiting { return slices.Concat(c.List, c.same) }

func (c Changes) paths() map[string]bool {
	out := make(map[string]bool, len(c.List)+len(c.same)+len(c.folders))
	for _, w := range c.all() {
		out[w.Path] = true
	}
	for _, dir := range c.folders {
		out[dir] = true
	}
	return out
}

// covers reports that paths holds rel or a folder above it.
func covers(paths map[string]bool, rel string) bool {
	for ; rel != "."; rel = path.Dir(rel) {
		if paths[rel] {
			return true
		}
	}
	return false
}

// changed walks the upper folder once. A file is compared with the project's
// only when both exist and have the same size. A folder that is closed to its
// owner is opened, or left out with asIs, because later commands see its mode.
func (l *layer) changed(ctx context.Context, asIs bool) (Changes, error) {
	var c Changes
	mark := sha256.New()
	var line []byte
	add := func(rel string, kind Kind) {
		c.List = append(c.List, Waiting{Path: rel, Kind: kind, Online: kind == Deleted && l.isOnline(rel, fingerprint{})})
	}
	addFile := func(rel string, kind Kind, known bool, st *unix.Stat_t) {
		w := Waiting{Path: rel, Kind: kind, stamp: fingerprintAt(st)}
		w.Online = l.isOnline(rel, w.stamp)
		w.Fetched = w.Online && !known
		c.List = append(c.List, w)
	}
	var walk func(dir string, fresh, hiding bool) error
	walk = func(dir string, fresh, hiding bool) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		up, real := filepath.Join(l.dir, "up", dir), filepath.Join(l.turn.Project, dir)
		open := accessible
		if fi, err := os.Lstat(up); asIs && err == nil && fi.Mode().Perm()&0o700 != 0o700 {
			if fi.Mode().Perm()&0o500 != 0o500 {
				c.folders = append(c.folders, dir)
				return nil
			}
			open = func(string) error { return nil } // it can be read as it is
		}
		if err := open(up); errors.Is(err, unix.ENAMETOOLONG) {
			add(path.Dir(dir), Special)
			return nil
		} else if err != nil {
			return err
		}
		if hiding = hiding || dir != "" && !fresh && opaque(up); hiding {
			fmt.Fprintf(mark, "%s\x00opaque\x00", dir)
			c.folders = append(c.folders, dir)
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
				addFile(rel, Added, known, &stats[i])
			case kind != unix.S_IFREG && kind != unix.S_IFLNK:
				add(rel, Special)
			case known && st.Size == was.Size && sameEntry(filepath.Join(up, name), filepath.Join(real, name)):
				if asIs {
					c.same = append(c.same, Waiting{Path: rel, Kind: Changed, stamp: fingerprintAt(&stats[i])})
				}
			case kind == unix.S_IFLNK:
				addFile(rel, Linked, known, &stats[i])
			default:
				addFile(rel, Changed, known, &stats[i])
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
