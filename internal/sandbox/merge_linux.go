package sandbox

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// absorb moves what sub's command wrote into this layer. The newer version of
// a file wins, and folders are joined. Both boxes are dead, and links are moved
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
	return os.Rename(src, dst)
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
