package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// This file lends the installed packages of one layer to others. They get a copy
// in a folder of its own, read-only and below what they write themselves: the
// layer that installed them goes on, and an install that runs there must not
// change files under a command here.

// The parts of a folder that SharePackages fills.
const (
	sharedProject = "project" // folders of installed packages
	sharedGomod   = "gomod"   // Go modules
	sharedCache   = "cache"   // downloads that an offline build reads
)

// buildDownloads are the downloads that a build without network reads from a cache.
// What an install unpacked into the project is not needed twice.
var buildDownloads = []string{"cargo/registry", "gradle/caches/modules-2"}

// SharePackages implements Layer.
func (l *layer) SharePackages(ctx context.Context, dir, last string) (string, error) {
	if err := l.mu.lock(ctx); err != nil {
		return "", err
	}
	defer l.mu.Unlock()
	if l.gone {
		return "", ErrLayerGone
	}
	type part struct {
		from, to string
		// alone says that a command replaced a folder above it.
		alone bool
	}
	var parts []part
	up := filepath.Join(l.dir, "up")
	tops, err := packageTops(up)
	if err != nil {
		return "", err
	}
	for _, top := range tops {
		parts = append(parts, part{filepath.Join(up, top.rel), path.Join(sharedProject, top.rel), top.alone})
	}
	if l.usedNetwork {
		parts = append(parts, part{from: filepath.Join(l.netGomod.dir, "up"), to: sharedGomod})
		for _, rel := range buildDownloads {
			parts = append(parts, part{from: filepath.Join(l.netCache.dir, "up", rel), to: path.Join(sharedCache, rel)})
		}
	}
	sum, found := sha256.New(), false
	for _, p := range parts {
		n, err := treeMark(ctx, sum, p.from, p.to)
		if err != nil {
			return "", err
		}
		found = found || n > 0
	}
	if !found {
		return "", nil
	}
	mark := hex.EncodeToString(sum.Sum(nil)[:12])
	if mark == last {
		return mark, nil
	}
	c := treeCopy{ctx: ctx, minFree: l.e.minFree, links: map[node]string{}}
	for _, p := range parts {
		if _, err := os.Lstat(p.from); errors.Is(err, os.ErrNotExist) {
			continue
		}
		to := filepath.Join(dir, p.to)
		err := os.MkdirAll(filepath.Dir(to), 0o755)
		if err == nil {
			err = c.entry(p.from, to, p.to)
		}
		// The box sees the modes of the folders above from the copy too.
		for a, b := filepath.Dir(p.from), filepath.Dir(to); err == nil && contains(up, a) && a != up; a, b = filepath.Dir(a), filepath.Dir(b) {
			var fi os.FileInfo
			if fi, err = os.Lstat(a); err == nil {
				err = os.Chmod(b, fi.Mode().Perm()|0o700)
			}
		}
		if fi, statErr := os.Lstat(to); err == nil && p.alone && statErr == nil && fi.IsDir() {
			err = unix.Lsetxattr(to, "user.overlay.opaque", []byte("y"), 0)
		}
		if err != nil {
			return "", fmt.Errorf("sandbox: the installed packages could not be copied: %w", err)
		}
	}
	return mark, nil
}

type packageTop struct {
	rel   string
	alone bool
}

// packageTops finds the folders of installed packages in an upper folder, also
// those that a command deleted.
func packageTops(up string) (tops []packageTop, err error) {
	var walk func(dir string, alone bool) error
	walk = func(dir string, alone bool) error {
		if err := accessible(filepath.Join(up, dir)); err != nil {
			return err
		}
		alone = alone || dir != "" && opaque(filepath.Join(up, dir))
		list, err := os.ReadDir(filepath.Join(up, dir))
		if err != nil {
			return err
		}
		for _, d := range list {
			rel := path.Join(dir, d.Name())
			switch {
			case hasGitPart(rel):
			case safety.DependencyFolder(rel+"/x") != "":
				tops = append(tops, packageTop{rel, alone})
			case d.IsDir():
				if err := walk(rel, alone); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return tops, walk("", false)
}

// skipShared says what is left out: caches that can be made again.
func skipShared(rel string) bool {
	in, ok := strings.CutPrefix(rel, sharedProject+"/")
	return ok && safety.ToolCache(in+"/x") != ""
}

// treeMark adds everything that a write below dir changes to sum, and counts what
// it found.
func treeMark(ctx context.Context, sum io.Writer, dir, rel string) (n int, err error) {
	var st unix.Stat_t
	if err := unix.Lstat(dir, &st); errors.Is(err, unix.ENOENT) || skipShared(rel) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		ctime := unix.TimespecToNsec(st.Ctim)
		if isWhiteout(&st) {
			ctime = 0 // overlayfs uses one file for all of them
		}
		fmt.Fprintf(sum, "%s\x00%d\x00%d\x00%d\x00", rel, st.Mode, st.Size, ctime)
		return 1, ctx.Err()
	}
	if err := accessible(dir); err != nil {
		return 0, err
	}
	if opaque(dir) {
		fmt.Fprintf(sum, "%s\x00opaque\x00", rel)
	}
	list, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	for _, d := range list {
		more, err := treeMark(ctx, sum, filepath.Join(dir, d.Name()), path.Join(rel, d.Name()))
		if err != nil {
			return 0, err
		}
		n += more
	}
	return n, nil
}

// treeCopy copies parts of an upper folder with overlayfs' marks for deleted files
// and replaced folders. No link is followed.
type treeCopy struct {
	ctx     context.Context
	minFree int64
	written int64
	// links are the files with more than one name, and their copy.
	links map[node]string
}

func (c *treeCopy) entry(from, to, rel string) error {
	if err := c.ctx.Err(); err != nil {
		return err
	}
	if skipShared(rel) {
		return nil
	}
	fi, err := os.Lstat(from)
	if err != nil {
		return err
	}
	switch {
	case fi.IsDir():
		if err := os.Mkdir(to, 0o700); err != nil {
			return err
		}
		if opaque(from) {
			if err := unix.Lsetxattr(to, "user.overlay.opaque", []byte("y"), 0); err != nil {
				return err
			}
		}
		list, err := os.ReadDir(from)
		if err != nil {
			return err
		}
		for _, d := range list {
			if err := c.entry(filepath.Join(from, d.Name()), filepath.Join(to, d.Name()), path.Join(rel, d.Name())); err != nil {
				return err
			}
		}
		return os.Chmod(to, fi.Mode().Perm()|0o700)
	case fi.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(from)
		if err != nil {
			return err
		}
		return os.Symlink(target, to)
	case isDeletedMark(fi):
		return unix.Mknod(to, unix.S_IFCHR, 0)
	case fi.Mode().IsRegular():
		return c.file(from, to, fi)
	}
	return nil // a pipe or a socket is no package
}

func (c *treeCopy) file(from, to string, fi os.FileInfo) error {
	id := fingerprintFrom(fi).node()
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Nlink > 1 {
		if first, ok := c.links[id]; ok {
			return os.Link(first, to)
		}
		c.links[id] = to
	}
	if fi.Mode().Perm()&0o400 == 0 {
		if err := os.Chmod(from, fi.Mode().Perm()|0o400); err != nil {
			return err
		}
	}
	in, err := os.OpenFile(from, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	if got, err := in.Stat(); err != nil || !os.SameFile(got, fi) {
		return errReplaced
	}
	if c.written += fi.Size(); c.written > 64<<20 {
		c.written = 0
		if free, ok := freeSpace(filepath.Dir(to)); ok && free < c.minFree {
			return fmt.Errorf("less than %s is free on the disk", size(c.minFree))
		}
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	// Python and make compare times.
	return errors.Join(err, out.Chmod(fi.Mode().Perm()|0o400), out.Close(), os.Chtimes(to, fi.ModTime(), fi.ModTime()))
}

// packages is a part of Turn.Packages, as a list of lower folders.
func (l *layer) packages(name string) []string {
	if l.turn.Packages == "" || l.git != nil {
		return nil
	}
	dir := filepath.Join(l.turn.Packages, name)
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return nil
	}
	return []string{dir}
}

// readPackages finds a path in Turn.Packages. The zero File says that it has none.
func (l *layer) readPackages(rel string) (File, error) {
	for _, cur := range l.packages(sharedProject) {
		parts, alone := strings.Split(rel, "/"), false
		for i, name := range parts {
			cur = filepath.Join(cur, name)
			fi, err := os.Lstat(cur)
			if errors.Is(err, os.ErrNotExist) {
				return File{Staged: alone}, nil
			}
			if err != nil {
				return File{}, err
			}
			last := i == len(parts)-1
			alone = alone || fi.IsDir() && opaque(cur)
			switch {
			case isDeletedMark(fi):
				return File{Staged: true}, nil
			case fi.Mode()&os.ModeSymlink != 0:
				return File{}, ErrLink
			case fi.IsDir() && last:
				return File{Staged: true, Exists: true, Dir: true, Path: cur, Alone: alone}, nil
			case fi.IsDir():
			case !last || !fi.Mode().IsRegular():
				return File{}, errNotRegular
			default:
				f, err := os.OpenFile(cur, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
				if err != nil {
					return File{}, err
				}
				defer f.Close()
				data, err := readCapped(f, fi)
				return File{Staged: true, Exists: true, Data: data, Mode: fi.Mode().Perm(), Path: cur}, err
			}
		}
	}
	return File{}, nil
}
