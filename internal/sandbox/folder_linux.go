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
	"slices"
	"strings"
	"syscall"

	"github.com/SniksaX/Konsolai/internal/safety"
	"golang.org/x/sys/unix"
)

const reasonTooLong = "its path is too long"

// wholeFolders replaces the files of each new folder that git ignores, and of each
// new one in a folder of installed packages that git does not track, by one entry.
// x can add the new folders of build output.
func (l *layer) wholeFolders(ctx context.Context, all []Entry, x *extras) ([]Entry, error) {
	fresh := map[string]bool{} // a folder on the way, and whether it is new
	var ask []string
	folded := map[string]bool{}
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
				if x != nil && x.fold[dir] {
					folded[dir] = true
				} else if isNew && !hasGitPart(dir) && !hidesText(dir) && !safety.CodeRunningFolder(dir, l.turn.ExtraSensitive) {
					if folded[dir] = l.top(dir+"/x") != ""; !folded[dir] {
						ask = append(ask, dir)
					}
				}
			}
		}
	}
	ignored, err := l.ignoredFolders(ctx, ask)
	if err != nil {
		return all, err
	}
	for dir := range ignored {
		folded[dir] = true
	}
	at := map[string]int{}
	var out []Entry
	for _, e := range all {
		dir := ""
		for i, c := range e.Path {
			if c == '/' && folded[e.Path[:i]] {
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
			reason := "a new folder that git ignores"
			if !ignored[dir] {
				reason = "a new folder of installed packages"
			}
			out = append(out, Entry{Path: dir, Kind: Folder, Reason: reason})
		}
		if e.Kind == Added || e.Kind == Linked {
			out[i].Files++
		}
		if e.Kind == Linked {
			target, _ := os.Readlink(filepath.Join(l.dir, "up", e.Path))
			if _, ok := otherPackage(e.Path, target); ok && !staysInside(e.Path[len(dir)+1:], target) {
				out[i].Links++
			}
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
func (l *layer) keepFolder(ctx context.Context, root *os.Root, dir string, leave *leaving, r KeepRequest, rep *Report) error {
	c, err := l.copyFolder(ctx, root, dir, leave)
	if err == nil {
		if err = c.place(r.Record); err == nil {
			rep.Kept = append(rep.Kept, c.change())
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

// place records the finished copy and moves it to its place.
func (c *folderCopy) place(record func(Change) error) error {
	if err := record(c.change()); err != nil {
		return fmt.Errorf("its change could not be recorded: %w", err)
	}
	return c.root.Rename(c.tmp, c.dir)
}

// keepLinked is keepFolder for folders with links to other packages. All of
// them are in their place before the first of these links is written. later are
// the links that come after them.
func (l *layer) keepLinked(ctx context.Context, root *os.Root, dirs, later []string, leave *leaving, r KeepRequest, rep *Report) (err error) {
	var copies []*folderCopy
	var there []string
	defer func() {
		for _, c := range copies {
			_ = root.RemoveAll(c.tmp)
		}
	}()
	for _, dir := range dirs {
		c, err := l.copyFolder(ctx, root, dir, leave)
		if c != nil {
			copies = append(copies, c)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			rep.Refused = append(rep.Refused, Refusal{dir, err.Error()})
			continue
		}
		there = append(there, dir)
	}
	f := l.future(later, there, leave)
	var placed []*folderCopy
	for _, c := range copies {
		if !hasString(there, c.dir) {
			continue
		}
		yes := map[string]bool{}
		for _, it := range c.other {
			rel := path.Join(c.dir, it.path)
			if why := f.missing(rel, it.link); why != "" {
				rep.Links = append(rep.Links, Refusal{rel, why})
			} else {
				yes[rel] = true
			}
		}
		c.choose(yes)
		if len(c.items) == 0 {
			continue // it held nothing but such links
		}
		if err := c.place(r.Record); err != nil {
			rep.Refused = append(rep.Refused, Refusal{c.dir, err.Error()})
			continue
		}
		placed = append(placed, c)
	}
	for _, c := range placed {
		if failed := l.writeLinks(root, c); len(failed) > 0 {
			rep.Links = append(rep.Links, failed...)
			c.drop(failed)
			// The newest record of a folder counts, so /undo finds it as it is.
			if recordErr := r.Record(c.change()); recordErr != nil {
				err = errors.Join(err, fmt.Errorf("sandbox: %s: its change could not be recorded: %w", VisibleName(c.dir), recordErr))
			}
		}
		rep.Kept = append(rep.Kept, c.change())
		rep.Refused = append(rep.Refused, c.left...)
		_, refreshErr := l.refresh(c.dir)
		err = errors.Join(err, refreshErr)
	}
	return err
}

// copyFolder makes the copy next to its place. The caller renames or removes
// it, also after an error.
func (l *layer) copyFolder(ctx context.Context, root *os.Root, dir string, leave *leaving) (*folderCopy, error) {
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
	c := &folderCopy{ctx: ctx, l: l, root: root, dir: dir, tmp: tmp, leave: leave, umask: umask(), minFree: l.e.minFree}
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
	leave    *leaving
	umask    os.FileMode
	minFree  int64
	written  int64
	items    []folderItem
	left     []Refusal
	// other are the links to other packages. late are the chosen ones, which
	// are in items too but not in the copy: writeLinks writes them.
	other, late []folderItem
}

// choose takes the links to other packages that are kept, by their full path.
func (c *folderCopy) choose(yes map[string]bool) {
	for _, it := range c.other {
		if yes[path.Join(c.dir, it.path)] {
			c.late = append(c.late, it)
		}
	}
	c.items = append(c.items, c.late...)
}

func (c *folderCopy) drop(list []Refusal) {
	c.items = slices.DeleteFunc(c.items, func(it folderItem) bool {
		return slices.ContainsFunc(list, func(r Refusal) bool { return r.Path == path.Join(c.dir, it.path) })
	})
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
		if c.leave.out(path.Join(c.dir, name), fi.IsDir()) {
			continue
		}
		target, why, other, err := folderPart(c.dir, src, name, fi)
		switch {
		case err != nil:
		case other:
			c.other = append(c.other, folderItem{path: name, link: target})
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

// folderPart says why a part of the new folder dir is not copied, or "". target
// is that of a link. other says that it points to another package, so that the
// rest of the answer decides about it (see links_linux.go).
func folderPart(dir, src, name string, fi os.FileInfo) (target, why string, other bool, err error) {
	switch {
	case len(src) >= unix.PathMax-512: // the other places of the copy have longer names
		return "", reasonTooLong, false, nil
	case hidesText(fi.Name()):
		return "", reasonName, false, nil
	case strings.EqualFold(fi.Name(), ".git"):
		return "", reasonGit, false, nil
	case fi.Mode()&os.ModeSymlink != 0:
		if target, err = os.Readlink(src); err == nil && !staysInside(name, target) {
			if _, other = otherPackage(path.Join(dir, name), target); !other {
				why = "the link leaves the folder: " + target
			}
		}
		return target, why, other, err
	case fi.IsDir(), fi.Mode().IsRegular(), isDeletedMark(fi):
		return "", "", false, nil
	}
	return "", "it is a pipe, a socket or a device", false, nil
}

// lookIn sets Version, Left and the links to other packages of a new folder.
func (l *layer) lookIn(ctx context.Context, e *Entry, leave *leaving) error {
	top := filepath.Join(l.dir, "up", e.Path)
	e.Left, e.links, e.hide = nil, nil, nil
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
		if leave.out(path.Join(e.Path, name), fi.IsDir()) {
			e.hide = append(e.hide, name)
			if fi.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target, why, other, err := folderPart(e.Path, p, name, fi)
		if other {
			e.links = append(e.links, folderItem{path: name, link: target})
		}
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
