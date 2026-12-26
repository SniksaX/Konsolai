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

	"github.com/SniksaX/Konsolai/internal/safety"
)

// overwrites compares what sub's command wrote in the project with what already
// waits in this layer and what the command did not see. lost are files whose
// waiting version would be gone. replaced are new files that an earlier command
// with network brought and nothing touched since: a second download is meant to
// replace the first.
func (l *layer) overwrites(sub *layer) (lost, replaced []string, err error) {
	at := func(x *layer, rel string) string { return filepath.Join(x.dir, "up", rel) }
	real := func(rel string) string { return filepath.Join(l.turn.Project, rel) }
	clash := func(rel string) {
		if sub.wasLent(rel) {
			return // the command saw this version
		}
		if _, err := os.Lstat(real(rel)); errors.Is(err, os.ErrNotExist) && l.isFetched(rel) {
			replaced = append(replaced, rel)
		} else {
			lost = append(lost, rel)
		}
	}
	// waits reports a version of a file that is not the project's.
	waits := func(rel string) bool { return !sameEntry(at(l, rel), real(rel)) }
	// below reports everything that waits in a folder and that skip does not
	// excuse.
	below := func(dir string, skip func(rel string) bool) error {
		return filepath.WalkDir(at(l, dir), func(p string, d os.DirEntry, err error) error {
			if d != nil && d.IsDir() && err == nil {
				err = accessible(p)
			}
			if err != nil || d.IsDir() {
				return err
			}
			rel := path.Join(dir, strings.TrimPrefix(p, at(l, dir)))
			if fi, err := d.Info(); err == nil && !isDeletedMark(fi) && waits(rel) && !skip(rel) {
				clash(rel)
			}
			return nil
		})
	}
	none := func(string) bool { return false }
	var walk func(dir string) error
	walk = func(dir string) error {
		if err := accessible(at(sub, dir)); err != nil {
			return err
		}
		list, err := os.ReadDir(at(sub, dir))
		if err != nil {
			return err
		}
		for _, d := range list {
			rel := path.Join(dir, d.Name())
			if hasGitPart(rel) {
				// It is never kept, and every git command writes it. In a
				// folder below the project's the user hears about it.
				if dir != "" {
					replaced = append(replaced, inBoth(at(l, rel), at(sub, rel), rel)...)
				}
				continue
			}
			kind, _, err := l.look(rel)
			if err != nil {
				return err
			}
			if kind == upNone {
				continue
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			switch {
			case fi.IsDir() && (kind == upDir || kind == upGone):
				if kind == upDir && opaque(at(sub, rel)) && l.isProjectFolder(rel) {
					// The command replaced the folder with all that is in it.
					err = below(rel, func(p string) bool { _, err := os.Lstat(at(sub, p)); return err == nil })
				}
				if err == nil {
					err = walk(rel)
				}
			case kind == upDir:
				err = below(rel, none)
			case kind == upGone:
				// This layer deleted it. Deleted again or a new name: fine.
				if _, statErr := os.Lstat(real(rel)); statErr == nil && !isDeletedMark(fi) {
					clash(rel)
				}
			case fi.IsDir() || !sub.wasLent(rel) && waits(rel) && !sameEntry(at(l, rel), at(sub, rel)):
				clash(rel)
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
	err = walk("")
	return lost, replaced, err
}

// inBoth lists the files that both folders, or files, hold in another version.
func inBoth(a, b, rel string) (out []string) {
	_ = filepath.WalkDir(b, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := strings.TrimPrefix(p, b)
		if _, err := os.Lstat(a + name); err == nil && !sameEntry(a+name, p) {
			out = append(out, rel+name)
		}
		return nil
	})
	return out
}

// isFetched reports a staged path that a network command brought and that did
// not change since.
func (l *layer) isFetched(rel string) bool {
	fi, err := os.Lstat(filepath.Join(l.dir, "up", rel))
	if err != nil {
		return false
	}
	return l.isOnline(rel, fingerprintFrom(fi))
}

// origin is a staged file as a command with network left it. No other command
// can make a file with the same number and time, wherever it moves or links it.
type origin struct {
	stamp fingerprint
	// work says that it can hold the turn's own work, because the command got
	// some.
	work bool
	// install is the number of the plain install that left it, or 0.
	install int
}

// isOnline reports a staged path that is as a command with network left it, and
// holds no work of the turn. The zero stamp is a deletion.
func (l *layer) isOnline(rel string, stamp fingerprint) bool {
	o, ok := l.brought[rel]
	return ok && !o.work && o.stamp == stamp
}

// noteBrought records what sub's command left in this layer. before is what
// waited until then, and in the plain install that ended well, or nil.
func (l *layer) noteBrought(sub *layer, before Changes, in *PlainInstall, dir string) error {
	c, err := l.changed(context.Background(), true)
	if err != nil {
		return err
	}
	seen, was, drafts, now := before.paths(), map[string]Waiting{}, map[string]bool{}, map[string]bool{}
	for i, w := range before.all() {
		was[w.Path] = w
		drafts[w.Path] = i < len(before.List) && w.stamp.exists && !w.Online
	}
	for _, w := range c.all() {
		now[w.Path] = w.Kind != Deleted
	}
	// A command that moved the turn's work can have put it anywhere.
	moved := false
	for rel := range sub.work {
		moved = moved || !now[rel] && was[rel].Kind != Deleted
	}
	for rel, o := range l.brought {
		_, before := was[rel]
		if _, there := now[rel]; before && !there && o.stamp.exists {
			delete(l.brought, rel) // this command took it away
		}
	}
	id := 0
	if in != nil {
		l.installs = append(l.installs, installRun{PlainInstall: *in, dir: filepath.ToSlash(dir), tops: map[string]bool{}})
		id = len(l.installs)
	}
	for i, w := range c.all() {
		old, ok := was[w.Path]
		switch {
		case ok && (old.Kind == Deleted) == (w.Kind == Deleted) && old.stamp.ino == w.stamp.ino:
			continue // the command did not write it: its files are other ones
		case drafts[w.Path] && !sub.wasLent(w.Path) && w.stamp.exists:
			continue // it wrote the same text, so it is still the turn's own work
		case !ok && !w.stamp.exists && covers(seen, w.Path):
			// An earlier command deleted the folder with all that is in it.
			l.inheritDeletion(w.Path)
			continue
		}
		if i < len(c.List) {
			o := origin{stamp: w.stamp, work: sub.work[w.Path] || w.stamp.exists && sub.workNodes[w.stamp.ino] || moved && safety.DependencyFolder(w.Path) == ""}
			if id > 0 && in.owns(dir, w.Path) {
				o.install = id
				l.installs[id-1].tops[safety.DependencyFolder(w.Path)] = true
			}
			l.brought[w.Path] = o
			l.foreign[w.stamp.node()] = true
		}
		if sub.wasLent(w.Path) {
			// It was made from the version that the turn's layer started with.
			l.base[w.Path] = l.was(w.Path)
		} else {
			l.base[w.Path] = sub.was(w.Path)
			l.belowDeleted(w, seen, func(rel string, _ fingerprint) {
				if fp := sub.was(rel); fp.exists {
					l.base[rel] = fp
				}
			})
		}
	}
	l.settled = c.paths()
	return nil
}

// sameEntry compares two files or links by content and by the right to run.
func sameEntry(a, b string) bool {
	fa, errA := os.Lstat(a)
	fb, errB := os.Lstat(b)
	if errA != nil || errB != nil || fa.Mode().Type() != fb.Mode().Type() {
		return false
	}
	if fa.Mode()&os.ModeSymlink != 0 {
		ta, _ := os.Readlink(a)
		tb, _ := os.Readlink(b)
		return ta == tb
	}
	return fa.Mode()&0o100 == fb.Mode()&0o100 && sameFile(a, b)
}

func draftsError(lost []string) error {
	names := make([]string, 0, 6)
	for i, p := range lost {
		if i == 5 {
			names = append(names, fmt.Sprintf("%d more", len(lost)-5))
			break
		}
		names = append(names, VisibleName(p))
	}
	return fmt.Errorf("%w: %s", ErrDrafts, strings.Join(names, ", "))
}

// absorb moves what sub's command wrote into this layer. overwrites has found
// nothing that would be lost. The newer version of a file wins, and folders are
// joined. Both boxes are dead, and links are moved
// and never followed.
func (l *layer) absorb(sub *layer) error {
	at := func(x *layer, name string) string { return filepath.Join(x.dir, name) }
	project := merger{l: l, sub: sub, project: true}
	if err := project.join(at(sub, "up"), at(l, "up"), ""); err != nil {
		return err
	}
	l.staleWork = true
	plain := merger{l: l, sub: sub}
	for _, name := range []string{"tmp", "home"} {
		if err := plain.join(at(sub, name), at(l, name), ""); err != nil {
			return err
		}
	}
	return nil
}

type merger struct {
	l, sub *layer
	// project says the folders are overlay layers of the project, with their
	// marks for deleted files and replaced folders.
	project bool
}

// parent makes the folders on the way to rel below dir and returns the last.
func (m merger) parent(dir, rel string) (string, error) {
	if rel == "." {
		return dir, accessible(dir)
	}
	for _, name := range strings.Split(rel, "/") {
		dir = filepath.Join(dir, name)
		fi, err := os.Lstat(dir)
		if err == nil && !fi.IsDir() {
			err = os.Remove(dir)
			fi = nil
		}
		if fi == nil {
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return "", err
			}
			if err := os.Mkdir(dir, 0o700); err != nil {
				return "", err
			}
		}
		if err := accessible(dir); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// join moves everything in the folder src into the folder dst.
func (m merger) join(src, dst, rel string) error {
	if err := errors.Join(accessible(src), accessible(dst)); err != nil {
		return err
	}
	list, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, d := range list {
		if err := m.put(filepath.Join(src, d.Name()), filepath.Join(dst, d.Name()), path.Join(rel, d.Name())); err != nil {
			return err
		}
	}
	return nil
}

// put moves one entry to dst.
func (m merger) put(src, dst, rel string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	var old unix.Stat_t
	err = unix.Lstat(dst, &old)
	if err != nil && !errors.Is(err, unix.ENOENT) {
		return err
	}
	there := err == nil
	oldDir := there && old.Mode&unix.S_IFMT == unix.S_IFDIR
	if !fi.IsDir() {
		if m.project && there && m.sub.lent[rel] && sameEntry(src, dst) {
			return nil
		}
		if there {
			if err := removeTree(dst); err != nil {
				return err
			}
		}
		m.settle(rel)
		return os.Rename(src, dst)
	}
	if err := accessible(src); err != nil {
		return err
	}
	// The command replaced a folder of the project: nothing older stays.
	replaced := m.project && opaque(src) && m.l.isProjectFolder(rel)
	if oldDir && !replaced {
		return m.join(src, dst, rel)
	}
	if there {
		if err := removeTree(dst); err != nil {
			return err
		}
		if m.project && !oldDir {
			// This layer had deleted the folder. Its other files stay deleted.
			if err := unix.Lsetxattr(src, "user.overlay.opaque", []byte("y"), 0); err != nil {
				return err
			}
		}
	}
	if m.project && m.l.isProjectFolder(rel) {
		for p := range m.l.mirror {
			if strings.HasPrefix(p, rel+"/") {
				delete(m.l.mirror, p)
			}
		}
	}
	return os.Rename(src, dst)
}

// settle ends the time of rel as a copy of the project's file.
func (m merger) settle(rel string) {
	if m.project {
		delete(m.l.mirror, rel)
	}
}
