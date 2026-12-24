package sandbox

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// This file reads and repairs the layer's upper folder. It runs only while no
// box is alive, so nothing in that folder changes underneath; links in it are
// still hostile and are never followed.

type upKind int

const (
	upNone    upKind = iota // the layer shows the project's own version
	upFile                  // changed or new regular file
	upLink                  // symbolic link
	upGone                  // deleted, or hidden by a replaced folder
	upDir                   // folder
	upSpecial               // pipe, socket or device
	upBadDir                // a folder on the way became a link
)

// look finds what the layer holds for a path. hiding says a folder on the way
// was deleted and made again, so the project's version no longer shows through.
func (l *layer) look(rel string) (kind upKind, hiding bool, err error) {
	parts := strings.Split(rel, "/")
	cur := filepath.Join(l.dir, "up")
	if err := accessible(cur); err != nil {
		return upNone, false, err
	}
	for i, name := range parts {
		cur = filepath.Join(cur, name)
		var st unix.Stat_t
		if err := unix.Lstat(cur, &st); errors.Is(err, unix.ENOENT) {
			if hiding {
				return upGone, true, nil
			}
			return upNone, false, nil
		} else if err != nil {
			return upNone, hiding, err
		}
		last := i == len(parts)-1
		switch st.Mode & unix.S_IFMT {
		case unix.S_IFDIR:
			if last {
				return upDir, hiding, nil
			}
			if err := accessible(cur); err != nil {
				return upNone, hiding, err
			}
			hiding = hiding || opaque(cur)
		case unix.S_IFLNK:
			if last {
				return upLink, hiding, nil
			}
			return upBadDir, hiding, nil
		case unix.S_IFREG:
			if last {
				return upFile, hiding, nil
			}
			return upGone, hiding, nil
		default:
			if isWhiteout(&st) || !last {
				return upGone, hiding, nil
			}
			return upSpecial, hiding, nil
		}
	}
	return upNone, hiding, nil
}

// accessible gives the owner a staged folder back: a command can chmod it.
func accessible(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm()&0o700 == 0o700 {
		return err
	}
	return os.Chmod(dir, fi.Mode().Perm()|0o700)
}

// isWhiteout recognises overlayfs' mark for a deleted file.
func isWhiteout(st *unix.Stat_t) bool {
	return st.Mode&unix.S_IFMT == unix.S_IFCHR && st.Rdev == 0
}

func opaque(dir string) bool {
	v := getxattr(dir, "user.overlay.opaque")
	return v == "y" || v == "x"
}

func getxattr(p, name string) string {
	b := make([]byte, 256)
	n, err := unix.Lgetxattr(p, name, b)
	if err != nil {
		return ""
	}
	return string(b[:n])
}

// readUp reads a staged regular file.
func (l *layer) readUp(rel string) ([]byte, os.FileMode, error) {
	p := filepath.Join(l.dir, "up", rel)
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, 0, err
	}
	if fi.Mode().Perm()&0o400 == 0 {
		_ = os.Chmod(p, fi.Mode().Perm()|0o400)
	}
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	b, err := readCapped(f, fi)
	return b, fi.Mode().Perm(), err
}

var (
	errTooLarge   = errors.New("the file is too large to copy (over 16 MiB)")
	errNotRegular = errors.New("it is not a regular file")
	errReplaced   = errors.New("it changed while it was read")
)

// readCapped reads an open file after checking that it is the regular file
// lstat saw.
func readCapped(f *os.File, want os.FileInfo) ([]byte, error) {
	got, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !got.Mode().IsRegular() {
		return nil, errNotRegular
	}
	if !os.SameFile(got, want) {
		return nil, errReplaced
	}
	if got.Size() > maxFileBytes {
		return nil, errTooLarge
	}
	b, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err == nil && len(b) > maxFileBytes {
		err = errTooLarge
	}
	return b, err
}

// refresh makes the layer agree with the project about one path: the staged
// version goes, and where a replaced folder would now hide the project's file,
// a copy of it takes its place. It returns the staged file or link that had to
// go because it stood in place of a folder on the way.
func (l *layer) refresh(rel string) (dropped string, err error) {
	parts := strings.Split(rel, "/")
	cur := filepath.Join(l.dir, "up")
	if err := accessible(cur); err != nil {
		return "", err
	}
	l.staleWork = true
	delete(l.mirror, rel)
	for p := range l.brought {
		if p == rel || strings.HasPrefix(p, rel+"/") {
			delete(l.brought, p)
		}
	}
	hiding := false
	for i, name := range parts {
		cur = filepath.Join(cur, name)
		var st unix.Stat_t
		err := unix.Lstat(cur, &st)
		if err != nil && !errors.Is(err, unix.ENOENT) {
			return dropped, err
		}
		found := err == nil
		if i == len(parts)-1 {
			if found {
				if err := removeTree(cur); err != nil {
					return dropped, err
				}
			}
			break
		}
		if found && st.Mode&unix.S_IFMT == unix.S_IFDIR {
			if err := accessible(cur); err != nil {
				return dropped, err
			}
			hiding = hiding || opaque(cur)
			continue
		}
		if found {
			if !isWhiteout(&st) {
				// The project still has a folder here, and the project wins.
				dropped = strings.Join(parts[:i+1], "/")
			}
			if err := os.Remove(cur); err != nil {
				return dropped, err
			}
			// The other files of the folder stay deleted for the box.
			hiding = true
		}
		if !hiding {
			break // Nothing here hides the project.
		}
		if err := os.Mkdir(cur, 0o755); err != nil {
			return dropped, err
		}
		if err := unix.Lsetxattr(cur, "user.overlay.opaque", []byte("y"), 0); err != nil {
			return dropped, err
		}
	}
	if !hiding {
		l.base[rel] = l.fingerprintOf(rel)
		return dropped, nil
	}
	root, err := os.OpenRoot(l.turn.Project)
	if err != nil {
		return dropped, err
	}
	defer root.Close()
	pf, err := readProject(root, rel)
	if err != nil || !pf.fp.exists {
		// A link, a folder or nothing: the box simply does not see it.
		l.base[rel] = pf.fp
		return dropped, nil
	}
	if err := os.WriteFile(cur, pf.data, pf.mode|0o200); err != nil {
		return dropped, err
	}
	// The version from before the read: a save during it counts as newer.
	l.base[rel], l.mirror[rel] = pf.fp, true
	return dropped, nil
}

// resetWork empties overlayfs' scratch folder after the upper folder was
// edited: its index could otherwise bring a removed file back.
func (l *layer) resetWork() error {
	if !l.staleWork {
		return nil
	}
	if err := freshWork(l.dir); err != nil {
		return err
	}
	l.staleWork = false
	return nil
}

func fingerprintFrom(fi os.FileInfo) fingerprint {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fingerprint{}
	}
	return fingerprint{true, uint64(st.Dev), st.Ino, st.Size, syscall.TimespecToNsec(st.Mtim), syscall.TimespecToNsec(st.Ctim)}
}

func fingerprintAt(st *unix.Stat_t) fingerprint {
	return fingerprint{true, uint64(st.Dev), st.Ino, st.Size, unix.TimespecToNsec(st.Mtim), unix.TimespecToNsec(st.Ctim)}
}

func (l *layer) fingerprintOf(rel string) fingerprint {
	fi, err := os.Lstat(filepath.Join(l.turn.Project, rel))
	if err != nil {
		return fingerprint{}
	}
	return fingerprintFrom(fi)
}

// fingerprintPlan notes the version of every planned file the next command
// will see. A file that still has a staged version keeps the version that one
// was made from.
func (l *layer) fingerprintPlan() error {
	for _, rel := range l.plan {
		kind, _, err := l.look(rel)
		if err != nil {
			return err
		}
		now := l.fingerprintOf(rel)
		if kind == upNone || kind == upGone && !now.exists {
			l.base[rel] = now
		}
	}
	for rel := range l.mirror {
		if l.base[rel] == l.fingerprintOf(rel) {
			continue
		}
		// The user changed a file that had to be copied into the layer.
		if _, err := l.refresh(rel); err != nil {
			return err
		}
	}
	return l.resetWork()
}

// projectFile is one file of the real project.
type projectFile struct {
	fp   fingerprint
	data []byte
	mode os.FileMode
}

var (
	errParentLink = errors.New("a folder on its path is a link")
	errParentFile = errors.New("a folder on its path is a file")
	errIsLink     = errors.New("the project file is a link")
	errIsFolder   = errors.New("it is a folder in the project")
)

// checkParents refuses a path that leads through a link.
func checkParents(root *os.Root, rel string) error {
	for i, c := range rel {
		if c != '/' {
			continue
		}
		fi, err := root.Lstat(rel[:i])
		switch {
		case errors.Is(err, os.ErrNotExist):
			return nil
		case err != nil:
			return err
		case fi.Mode()&os.ModeSymlink != 0:
			return errParentLink
		case !fi.IsDir():
			return errParentFile
		}
	}
	return nil
}

// readProject reads a file of the project without following any link. A file
// that does not exist is not an error.
func readProject(root *os.Root, rel string) (projectFile, error) {
	var pf projectFile
	if err := checkParents(root, rel); err != nil {
		return pf, err
	}
	fi, err := root.Lstat(rel)
	if errors.Is(err, os.ErrNotExist) {
		return pf, nil
	}
	if err != nil {
		return pf, err
	}
	pf.fp = fingerprintFrom(fi)
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		return pf, errIsLink
	case fi.IsDir():
		return pf, errIsFolder
	case !fi.Mode().IsRegular():
		return pf, errNotRegular
	}
	f, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return pf, err
	}
	defer f.Close()
	pf.mode = fi.Mode().Perm()
	pf.data, err = readCapped(f, fi)
	return pf, err
}

// sameFile compares a staged file with the project's without a size limit.
func sameFile(a, b string) bool {
	fa, err := os.OpenFile(a, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer fa.Close()
	fb, err := os.OpenFile(b, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer fb.Close()
	sa, errA := fa.Stat()
	sb, errB := fb.Stat()
	if errA != nil || errB != nil || !sa.Mode().IsRegular() || !sb.Mode().IsRegular() || sa.Size() != sb.Size() {
		return false
	}
	ba, bb := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		na, errA := io.ReadFull(fa, ba)
		nb, errB := io.ReadFull(fb, bb)
		if !bytes.Equal(ba[:na], bb[:nb]) {
			return false
		}
		if errA != nil || errB != nil {
			return errors.Is(errA, io.EOF) || errors.Is(errA, io.ErrUnexpectedEOF)
		}
	}
}
