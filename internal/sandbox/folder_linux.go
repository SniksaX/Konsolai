package sandbox

import (
	"bytes"
	"context"
	"crypto/rand"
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

	"github.com/SniksaX/Konsolai/internal/safety"
	"golang.org/x/sys/unix"
)

const reasonTooLong = "its path is too long"

// wholeFolders replaces the files of each new folder that git ignores, such as
// node_modules, by one entry.
func (l *layer) wholeFolders(ctx context.Context, all []Entry) ([]Entry, error) {
	fresh := map[string]bool{} // a folder on the way, and whether it is new
	var ask []string
	for _, e := range all {
		if e.Kind == Deleted {
			continue
		}
		for i, c := range e.Path {
			if c != '/' {
				continue
			}
			dir := e.Path[:i]
			isNew, known := fresh[dir]
			if !known {
				_, err := os.Lstat(filepath.Join(l.turn.Project, dir))
				isNew = errors.Is(err, os.ErrNotExist)
				fresh[dir] = isNew
				// A folder like .husky runs its files whatever git ignores.
				if isNew && !hasGitPart(dir) && !hidesText(dir) && !safety.CodeRunningFolder(dir, l.turn.ExtraSensitive) {
					ask = append(ask, dir)
				}
			}
		}
	}
	ignored, err := l.ignoredFolders(ctx, ask)
	if err != nil || len(ignored) == 0 {
		return all, err
	}
	at := map[string]int{}
	var out []Entry
	for _, e := range all {
		dir := ""
		for i, c := range e.Path {
			if c == '/' && ignored[e.Path[:i]] {
				dir = e.Path[:i]
				break
			}
		}
		if dir == "" {
			out = append(out, e)
			continue
		}
		i, ok := at[dir]
		if !ok {
			i = len(out)
			at[dir] = i
			out = append(out, Entry{Path: dir, Kind: Folder, Reason: "a new folder that git ignores"})
		}
		if e.Kind == Added || e.Kind == Linked {
			out[i].Files++
		}
	}
	return out, nil
}

// ignoredFolders asks git, with the ignore rules of the project and of the
// user. The rules a command staged do not count.
func (l *layer) ignoredFolders(ctx context.Context, dirs []string) (map[string]bool, error) {
	if len(dirs) == 0 || systemTool("git") == "" {
		return nil, nil
	}
	if fi, err := os.Lstat(filepath.Join(l.turn.Project, ".git")); err != nil || !fi.IsDir() {
		return nil, nil
	}
	sub, err := l.openGit(ctx)
	if err != nil {
		return nil, err
	}
	defer sub.Close()
	// The folder does not exist for git, so it is asked about a file in it.
	const probe = "/konsolai-probe"
	var in bytes.Buffer
	for _, d := range dirs {
		in.WriteString(d + probe + "\x00")
	}
	if err := os.WriteFile(filepath.Join(sub.dir, "tmp", "dirs"), in.Bytes(), 0o600); err != nil {
		return nil, err
	}
	out, err := sub.Run(ctx, Command{Line: "git check-ignore -z --stdin < /tmp/dirs > /tmp/ignored", ReadOnly: true})
	if err != nil {
		return nil, err
	}
	if out.ExitCode != 0 {
		return nil, nil // nothing is ignored, or git cannot read the repository
	}
	list, err := sub.readTmp("ignored")
	if err != nil {
		return nil, err
	}
	ignored := map[string]bool{}
	for _, p := range strings.Split(string(list), "\x00") {
		if d, ok := strings.CutSuffix(p, probe); ok {
			ignored[d] = true
		}
	}
	return ignored, nil
}

// keepFolder copies a new folder to the project as one change: a copy next to
// its place, then one rename. What may not be kept is left out and reported.
func (l *layer) keepFolder(ctx context.Context, root *os.Root, dir string, r KeepRequest, rep *Report) error {
	c, err := l.copyFolder(ctx, root, dir)
	if err == nil {
		change := c.change()
		if err = r.Record(change); err != nil {
			err = fmt.Errorf("its change could not be recorded: %w", err)
		} else if err = root.Rename(c.tmp, dir); err == nil {
			rep.Kept = append(rep.Kept, change)
			rep.Refused = append(rep.Refused, c.left...)
			_, err = l.refresh(dir)
			return err
		}
	}
	if c != nil {
		_ = root.RemoveAll(c.tmp)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	rep.Refused = append(rep.Refused, Refusal{dir, err.Error()})
	return nil
}

// copyFolder makes the copy next to its place. The caller renames or removes
// it, also after an error.
func (l *layer) copyFolder(ctx context.Context, root *os.Root, dir string) (*folderCopy, error) {
	if err := checkParents(root, dir); err != nil {
		return nil, err
	}
	if _, err := root.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		return nil, errConflict
	}
	parent := path.Dir(dir)
	if err := root.MkdirAll(parent, 0o777); err != nil {
		return nil, err
	}
	var id [8]byte
	_, _ = rand.Read(id[:])
	tmp := path.Join(parent, ".konsolai-keep-"+hex.EncodeToString(id[:]))
	c := &folderCopy{ctx: ctx, l: l, root: root, dir: dir, tmp: tmp, umask: umask(), minFree: l.e.minFree}
	return c, c.folder("")
}

func (c *folderCopy) change() Change {
	return Change{Path: c.dir, Files: len(c.items), AfterHash: markOf(c.items),
		Diff: fmt.Sprintf("new folder: %d files, contents not stored\n", len(c.items))}
}

type folderCopy struct {
	ctx      context.Context
	l        *layer
	root     *os.Root
	dir, tmp string
	umask    os.FileMode
	minFree  int64
	written  int64
	items    []folderItem
	left     []Refusal
}

func (c *folderCopy) folder(rel string) error {
	from := filepath.Join(c.l.dir, "up", c.dir, rel)
	if err := accessible(from); err != nil {
		return err
	}
	if err := c.root.Mkdir(path.Join(c.tmp, rel), 0o777); err != nil {
		return err
	}
	list, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, d := range list {
		if err := c.ctx.Err(); err != nil {
			return err
		}
		name := path.Join(rel, d.Name())
		src := filepath.Join(from, d.Name())
		fi, err := d.Info()
		if err != nil {
			return err
		}
		target, why, err := folderPart(src, name, fi)
		switch {
		case err != nil:
		case why != "":
			c.left = append(c.left, Refusal{path.Join(c.dir, name), why})
		case fi.IsDir():
			err = c.folder(name)
		case target != "":
			c.items = append(c.items, folderItem{path: name, link: target})
			err = c.root.Symlink(target, path.Join(c.tmp, name))
		case fi.Mode().IsRegular():
			c.items = append(c.items, folderItem{path: name, size: fi.Size()})
			err = c.file(src, path.Join(c.tmp, name), fi)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// folderPart says why a part of a new folder is not copied, or "". target is
// that of a link.
func folderPart(src, name string, fi os.FileInfo) (target, why string, err error) {
	switch {
	case len(src) >= unix.PathMax-512: // the other places of the copy have longer names
		return "", reasonTooLong, nil
	case hidesText(fi.Name()):
		return "", reasonName, nil
	case strings.EqualFold(fi.Name(), ".git"):
		return "", reasonGit, nil
	case fi.Mode()&os.ModeSymlink != 0:
		if target, err = os.Readlink(src); err == nil && !staysInside(name, target) {
			why = "the link leaves the folder: " + target
		}
		return target, why, err
	case fi.IsDir(), fi.Mode().IsRegular(), isDeletedMark(fi):
		return "", "", nil
	}
	return "", "it is a pipe, a socket or a device", nil
}

// lookIn sets Version and Left of a new folder.
func (l *layer) lookIn(ctx context.Context, e *Entry) error {
	top := filepath.Join(l.dir, "up", e.Path)
	sum := sha256.New()
	err := filepath.WalkDir(top, func(p string, d os.DirEntry, err error) error {
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(sum, "%q %v %v\n", p, fi.Mode(), fingerprintFrom(fi))
		if p == top {
			return nil
		}
		name := p[len(top)+1:]
		_, why, err := folderPart(p, name, fi)
		if why != "" {
			e.Left = append(e.Left, Refusal{path.Join(e.Path, name), why})
			if fi.IsDir() {
				return filepath.SkipDir
			}
		}
		return err
	})
	e.Version = hex.EncodeToString(sum.Sum(nil))
	return err
}

func isDeletedMark(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && fi.Mode()&os.ModeCharDevice != 0 && st.Rdev == 0
}

// staysInside allows only a link that names a place in the folder without
// leaving it on the way. All links of the folder obey this, so no chain of
// them leads out either.
func staysInside(rel, target string) bool {
	if target == "" || path.IsAbs(target) || hidesText(target) || upAfterName(target) {
		return false
	}
	return filepath.IsLocal(path.Join(path.Dir(rel), target)) && !hasGitPart(target)
}

func (c *folderCopy) file(from, to string, fi os.FileInfo) error {
	if fi.Mode().Perm()&0o400 == 0 {
		if err := os.Chmod(from, fi.Mode().Perm()|0o400); err != nil {
			return err
		}
	}
	src, err := os.OpenFile(from, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer src.Close()
	if got, err := src.Stat(); err != nil || !got.Mode().IsRegular() || !os.SameFile(got, fi) {
		return errNotRegular
	}
	if c.written += fi.Size(); c.written > 64<<20 {
		c.written = 0
		if free, ok := freeSpace(c.l.turn.Project); ok && free < c.minFree {
			return fmt.Errorf("less than %s is free on the disk", size(c.minFree))
		}
	}
	mode := 0o666 &^ c.umask
	if fi.Mode()&0o100 != 0 {
		mode = 0o777 &^ c.umask
	}
	dst, err := c.root.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return errors.Join(err, dst.Close())
}
