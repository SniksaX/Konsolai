package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// overwrites compares what sub's command wrote in the project with what already
// waits in this layer, which the command did not see. lost are files whose
// waiting version would be gone. replaced are new files that an earlier command
// with network brought and nothing touched since: a second download is meant to
// replace the first.
func (l *layer) overwrites(sub *layer) (lost, replaced []string, err error) {
	at := func(x *layer, rel string) string { return filepath.Join(x.dir, "up", rel) }
	real := func(rel string) string { return filepath.Join(l.turn.Project, rel) }
	clash := func(rel string) {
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
				continue // never kept, and every git command writes it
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
			case fi.IsDir() || waits(rel) && !sameEntry(at(l, rel), at(sub, rel)):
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

// isFetched reports a staged path that a network command brought and that did
// not change since.
func (l *layer) isFetched(rel string) bool {
	fi, err := os.Lstat(filepath.Join(l.dir, "up", rel))
	if err != nil {
		return false
	}
	return l.fetchedAt(rel, fingerprintFrom(fi).ctim)
}

func (l *layer) fetchedAt(rel string, ctime int64) bool {
	for p := rel; len(l.fetched) > 0 && p != "."; p = path.Dir(p) {
		if at, ok := l.fetched[p]; ok {
			return ctime <= at
		}
	}
	return false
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
	now, err := l.clock()
	if err != nil {
		return err
	}
	for rel, at := range l.fetched {
		if at == 0 {
			l.fetched[rel] = now
		}
	}
	plain := merger{l: l, sub: sub}
	for _, name := range []string{"tmp", "home"} {
		if err := plain.join(at(sub, name), at(l, name), ""); err != nil {
			return err
		}
	}
	// Set only when the shared folders were in use elsewhere.
	if err := plain.join(filepath.Join(sub.gomod.dir, "up"), filepath.Join(l.gomod.dir, "up"), ""); err != nil {
		return err
	}
	if err := plain.join(filepath.Join(sub.cache.dir, "up"), filepath.Join(l.cache.dir, "up"), ""); err != nil {
		return err
	}
	// The rest of this turn may still need what does not last.
	if sub.sharedLock != nil {
		from, to := filepath.Join(l.shared, "cache"), filepath.Join(l.cache.dir, "up")
		if err := eachPassing(from, "", func(rel string) error {
			dst, err := plain.parent(to, path.Dir(rel))
			if err != nil {
				return err
			}
			return plain.put(filepath.Join(from, rel), filepath.Join(dst, path.Base(rel)), rel)
		}); err != nil {
			return err
		}
	}
	return errors.Join(freshWork(l.gomod.dir), freshWork(l.cache.dir))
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
		if there {
			if err := removeTree(dst); err != nil {
				return err
			}
		}
		m.settle(rel)
		m.fetch(rel)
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
		if err := m.settleAll(src, rel); err != nil {
			return err
		}
	}
	m.fetch(rel)
	return os.Rename(src, dst)
}

// fetch notes that a network command brought rel. absorb sets the time.
func (m merger) fetch(rel string) {
	if m.project {
		m.l.fetched[rel] = 0
	}
}

// settle notes which version of the project's file the command saw.
func (m merger) settle(rel string) {
	if !m.project {
		return
	}
	delete(m.l.mirror, rel)
	if saw := m.sub.was(rel); saw != m.l.was(rel) {
		m.l.base[rel] = saw
	}
}

func (m merger) settleAll(src, rel string) error {
	for p := range m.l.mirror {
		if strings.HasPrefix(p, rel+"/") {
			delete(m.l.mirror, p)
		}
	}
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // a folder without permissions holds only new files
		}
		if !d.IsDir() {
			m.settle(path.Join(rel, strings.TrimPrefix(p, src)))
		}
		return nil
	})
}
