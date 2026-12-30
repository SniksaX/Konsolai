package sandbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Read implements Layer.
func (l *layer) Read(ctx context.Context, rel string) (File, error) {
	if err := l.mu.lock(ctx); err != nil {
		return File{}, err
	}
	defer l.mu.Unlock()
	if l.gone {
		return File{}, ErrLayerGone
	}
	rel = path.Clean(rel)
	f, err := l.readStaged(rel)
	f.Moved = f.Staged && !f.Dir && l.conflict(rel, l.fingerprintOf(rel))
	return f, err
}

func (l *layer) readStaged(rel string) (File, error) {
	kind, hiding, err := l.look(rel)
	if err != nil {
		return File{}, err
	}
	switch kind {
	case upNone:
		return l.readPackages(rel)
	case upGone:
		return File{Staged: true}, nil
	case upDir:
		f := File{Staged: true, Exists: true, Dir: true}
		if !hiding && !opaque(filepath.Join(l.dir, "up", rel)) {
			if below, err := l.readPackages(rel); err == nil && below.Dir {
				f.Path, f.Alone = below.Path, below.Alone
			}
		}
		return f, nil
	case upLink, upBadDir:
		return File{}, ErrLink
	case upSpecial:
		return File{}, errNotRegular
	}
	data, mode, err := l.readUp(rel)
	return File{Staged: true, Exists: true, Data: data, Mode: mode, Path: filepath.Join(l.dir, "up", rel)}, err
}

// Stage implements Layer.
func (l *layer) Stage(ctx context.Context, rel string, seen File, data []byte) error {
	if err := l.mu.lock(ctx); err != nil {
		return err
	}
	defer l.mu.Unlock()
	if l.gone {
		return ErrLayerGone
	}
	rel = path.Clean(rel)
	if hasGitPart(rel) || !filepath.IsLocal(rel) || rel == "." {
		return errors.New("sandbox: " + reasonGit)
	}
	if len(data) > maxFileBytes {
		return errTooLarge
	}
	now, err := l.readStaged(rel)
	if err != nil {
		return err
	}
	if now.Dir {
		return errIsFolder
	}
	mode := 0o666 &^ umask()
	fresh := !now.Staged
	var from fingerprint
	if fresh {
		root, err := os.OpenRoot(l.turn.Project)
		if err != nil {
			return err
		}
		defer root.Close()
		old, err := readProject(root, rel)
		if err != nil {
			return err
		}
		now, from = File{Exists: old.fp.exists, Data: old.data, Mode: old.mode}, old.fp
	}
	if now.Exists != seen.Exists || !bytes.Equal(now.Data, seen.Data) {
		return ErrMoved
	}
	if now.Exists {
		mode = now.Mode
	}
	if err := l.put(rel, data, mode); err != nil {
		return err
	}
	if fresh {
		l.base[rel] = from
	}
	delete(l.brought, rel)
	l.named[rel] = true
	return nil
}

// put writes a file into the upper folder. No box is alive.
func (l *layer) put(rel string, data []byte, mode os.FileMode) error {
	if err := l.makeParents(rel); err != nil {
		return err
	}
	var id [8]byte
	_, _ = rand.Read(id[:])
	tmp := filepath.Join(l.dir, "etc", "stage-"+hex.EncodeToString(id[:]))
	err := os.WriteFile(tmp, data, 0o600)
	if err == nil {
		err = os.Chmod(tmp, mode|0o600)
	}
	if err == nil {
		err = os.Rename(tmp, filepath.Join(l.dir, "up", rel))
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	delete(l.mirror, rel)
	return err
}

// makeParents makes the folders on the way to rel in the upper folder and
// takes the mark of a deleted file away from rel itself.
func (l *layer) makeParents(rel string) error {
	cur := filepath.Join(l.dir, "up")
	if err := accessible(cur); err != nil {
		return err
	}
	l.staleWork = true
	for i, c := range rel + "/" {
		if c != '/' {
			continue
		}
		last := i == len(rel)
		p := filepath.Join(cur, rel[:i])
		var st unix.Stat_t
		err := unix.Lstat(p, &st)
		if err != nil && !errors.Is(err, unix.ENOENT) {
			return err
		}
		gone := err == nil && isWhiteout(&st)
		if gone {
			if err := os.Remove(p); err != nil {
				return err
			}
		}
		if last {
			return nil
		}
		if err == nil && !gone {
			switch st.Mode & unix.S_IFMT {
			case unix.S_IFDIR:
				if err := accessible(p); err != nil {
					return err
				}
				continue
			case unix.S_IFLNK:
				return ErrLink
			}
			return errParentFile
		}
		mode := os.FileMode(0o777) &^ umask()
		if !gone {
			if fi, err := os.Lstat(filepath.Join(l.turn.Project, rel[:i])); err == nil {
				if !fi.IsDir() {
					return errParentFile
				}
				mode = fi.Mode().Perm()
			}
		}
		if err := os.Mkdir(p, 0o700); err != nil {
			return err
		}
		if err := os.Chmod(p, mode|0o700); err != nil {
			return err
		}
		if gone {
			// What the folder held stays deleted.
			if err := unix.Lsetxattr(p, "user.overlay.opaque", []byte("y"), 0); err != nil {
				return err
			}
		}
	}
	return nil
}
