package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// Preview implements Layer.
func (l *layer) Preview(ctx context.Context, extras bool) (Preview, error) {
	var p Preview
	if err := l.mu.lock(ctx); err != nil {
		return p, err
	}
	defer l.mu.Unlock()
	if l.gone {
		return p, ErrLayerGone
	}
	now, err := l.changed(ctx, false)
	if err != nil {
		return p, err
	}
	p.Mark = now.Mark
	l.tracked = nil // the user can have changed it meanwhile
	l.offered = l.offered || extras
	sorted := l.sortPackages(ctx, now)
	files, err := l.scan(ctx, "")
	if err != nil {
		return p, err
	}
	files = sorted.keep(ctx, files)
	if extras {
		if sorted.extras, err = l.findExtras(ctx, files); err != nil {
			return p, err
		}
	}
	all, err := l.wholeFolders(ctx, files, sorted.extras)
	if err != nil {
		return p, err
	}
	root, err := os.OpenRoot(l.turn.Project)
	if err != nil {
		return p, err
	}
	defer root.Close()
	refuse := func(rel, why string) { p.Refused = append(p.Refused, Refusal{rel, why}) }
	// A command can leave very many files. Those the file tools wrote were
	// each named by the model.
	files, all, count := sorted.stay(files, all, l.named)
	for top, n := range count {
		if n > MaxFolderFiles && l.top(top+"/x") == "" {
			refuse(top, tooManyFiles(n))
		}
	}
	if err := sorted.place(ctx, files, all, count); err != nil {
		return p, err
	}
	p.Packages = sorted.Packages
	git := map[string]bool{}
	used := 0
	look := func(e Entry) (v verdict) {
		if e.Kind == Linked {
			v = l.prepareLink(root, e)
		} else {
			v = l.prepare(root, e.Path, KeepRequest{})
		}
		if v.write != nil {
			if used += len(v.write.Before) + len(v.write.After); used > maxKeepBytes {
				v = verdict{refuse: reasonBudget}
			}
		}
		return v
	}
	for _, e := range all {
		if err := ctx.Err(); err != nil {
			return p, err
		}
		switch {
		case sorted.extras.key(e) != "":
			continue // after the others, which must not lose their room to them
		case hasGitPart(e.Path):
			repo := e.Path[:gitPartEnd(e.Path)]
			if e.Path != repo+"/index" && !git[repo] {
				git[repo] = true
				refuse(repo, reasonGit)
			}
			continue
		case e.Kind == Folder:
			p.Folders = append(p.Folders, e)
			p.Refused = append(p.Refused, e.Left...)
			continue
		case e.Never:
			refuse(e.Path, e.Reason)
			continue
		case !l.named[e.Path] && count[e.Group] > MaxFolderFiles:
			continue
		}
		v := look(e)
		switch {
		case v.refuse == reasonConflict:
			p.Conflicts = append(p.Conflicts, e.Path)
		case v.refuse != "":
			refuse(e.Path, v.refuse)
		case v.write != nil:
			h := Held{Change: v.write.Change, Reason: v.held, Show: v.show, Late: v.late, Install: e.Install, Other: e.Other}
			if safety.DependencyFolder(e.Path) != "" && (e.Install || e.Other) {
				h.Reason, h.Late = "", false // Packages says it all
			}
			p.Offers = append(p.Offers, h)
		}
	}
	if p.Extras, err = sorted.extras.group(ctx, l, all, look); err != nil {
		return p, err
	}
	sort.Slice(p.Offers, func(i, j int) bool { return p.Offers[i].Path < p.Offers[j].Path })
	sort.Slice(p.Refused, func(i, j int) bool { return p.Refused[i].Path < p.Refused[j].Path })
	sort.Strings(p.Conflicts)
	return p, nil
}

func tooManyFiles(n int) string {
	return fmt.Sprintf("it has %d changed files; at most %d are kept from a folder that git does not ignore", n, MaxFolderFiles)
}

// KeepAll implements Layer.
func (l *layer) KeepAll(ctx context.Context, s Selection) (rep Report, err error) {
	if err := l.mu.lock(ctx); err != nil {
		return rep, err
	}
	defer l.mu.Unlock()
	if l.gone {
		return rep, ErrLayerGone
	}
	if s.Record == nil {
		return rep, errNoRecord
	}
	now, err := l.changed(ctx, false)
	if err != nil {
		return rep, err
	}
	if now.Mark != s.Mark {
		return rep, ErrMoved
	}
	root, err := os.OpenRoot(l.turn.Project)
	if err != nil {
		return rep, err
	}
	defer root.Close()

	// Every check, and the slow copies, come before the first write.
	r := KeepRequest{Record: s.Record, Approved: s.Approved}
	var files, links, last []*pending
	paths := make([]string, 0, len(s.Approved))
	for rel := range s.Approved {
		paths = append(paths, rel)
	}
	sort.Strings(paths)
	for _, rel := range paths {
		kind, _, err := l.look(rel)
		if err != nil {
			return rep, err
		}
		var v verdict
		if kind == upLink {
			v = l.prepareLink(root, Entry{Path: rel, Kind: Linked})
		} else {
			v = l.prepare(root, rel, r)
		}
		switch {
		case v.refuse != "":
			rep.Refused = append(rep.Refused, Refusal{rel, v.refuse})
		case v.write == nil || v.write.Approval != s.Approved[rel]:
			rep.Refused = append(rep.Refused, Refusal{rel, "it is not the version you saw"})
		case kind == upLink:
			if _, ok := otherPackage(rel, v.write.Link); ok {
				last = append(last, v.write)
			} else {
				links = append(links, v.write)
			}
		default:
			files = append(files, v.write)
		}
	}
	if len(rep.Refused) > 0 {
		return rep, nil
	}
	var folders []*folderCopy
	defer func() {
		for _, c := range folders {
			_ = root.RemoveAll(c.tmp)
		}
	}()
	leave := l.sortPackages(ctx, now).without(s.Without)
	chosen := map[string]bool{}
	for _, rel := range s.Links {
		chosen[rel] = true
	}
	for _, dir := range s.Folders {
		c, err := l.copyFolder(ctx, root, dir, leave)
		if c != nil {
			folders = append(folders, c)
		}
		if ctx.Err() != nil {
			return rep, ctx.Err()
		}
		if err != nil {
			rep.Refused = append(rep.Refused, Refusal{dir, err.Error()})
			return rep, nil
		}
		c.choose(chosen)
	}
	if err := ctx.Err(); err != nil {
		return rep, err
	}

	// From here on it runs to the end or takes everything back.
	var done []*pending
	var placed []*folderCopy
	fail := func(rel string, cause error) (Report, error) {
		for _, c := range placed {
			cause = errors.Join(cause, root.Rename(c.dir, c.tmp))
		}
		back := takeBack(root, done, s.Record)
		rep.Kept = nil
		rep.Refused = append(rep.Refused, Refusal{rel, cause.Error()})
		return rep, back
	}
	writeAll := func(list []*pending, check func(*pending) string) (string, error) {
		for _, p := range list {
			if why := check(p); why != "" {
				return p.Path, errors.New(why)
			}
			if err := s.Record(p.Change); err != nil {
				return p.Path, fmt.Errorf("its change could not be recorded: %w", err)
			}
			if err := write(root, p); err != nil {
				_ = s.Record(p.reverse())
				return p.Path, err
			}
			done = append(done, p)
			rep.Kept = append(rep.Kept, p.Change)
		}
		return "", nil
	}
	// The target of a link may have come with the files before it.
	if rel, err := writeAll(append(files, links...), func(p *pending) string {
		if p.Link == "" {
			return ""
		}
		return l.badLink(p.Path, p.Link)
	}); err != nil {
		return fail(rel, err)
	}
	for _, c := range folders {
		if err := c.place(s.Record); err != nil {
			return fail(c.dir, err)
		}
		placed = append(placed, c)
		rep.Kept = append(rep.Kept, c.change())
		rep.Refused = append(rep.Refused, c.left...)
	}
	// Links to other packages come last, and look at what is there now.
	for _, c := range placed {
		if failed := l.writeLinks(root, c); len(failed) > 0 {
			return fail(failed[0].Path, errors.New(failed[0].Reason))
		}
	}
	if rel, err := writeAll(last, func(p *pending) string {
		if why := l.badLink(p.Path, p.Link); why != "" {
			return why
		}
		return l.future(nil, nil, nil).dangles(p.Path, p.Link)
	}); err != nil {
		return fail(rel, err)
	}
	folders = nil
	for _, c := range rep.Kept {
		if _, refreshErr := l.refresh(c.Path); refreshErr != nil {
			err = errors.Join(err, refreshErr)
		}
	}
	return rep, err
}

// reverse is the change that undoes p, for the record.
func (p *pending) reverse() Change {
	c := Change{Path: p.Path, Existed: !p.Deleted, Before: p.After, After: p.Before, Deleted: !p.Existed, Diff: "taken back: not everything could be copied\n"}
	if p.Existed {
		c.AfterHash = hashOf(p.Before)
	}
	return c
}

// takeBack undoes finished writes, the last one first. A file that someone
// changed in that moment stays, and the error names it.
func takeBack(root *os.Root, done []*pending, record func(Change) error) (err error) {
	for i := len(done) - 1; i >= 0; i-- {
		p := done[i]
		back := &pending{Change: p.reverse(), mode: p.oldMode}
		if fi, statErr := root.Lstat(p.Path); statErr == nil {
			back.fp = fingerprintFrom(fi)
			if back.fp != p.wrote {
				err = errors.Join(err, fmt.Errorf("sandbox: %s was changed while it was copied and stays as it is", VisibleName(p.Path)))
				continue
			}
		}
		if writeErr := write(root, back); writeErr != nil {
			err = errors.Join(err, fmt.Errorf("sandbox: %s could not be taken back: %w", VisibleName(p.Path), writeErr))
			continue
		}
		_ = record(back.Change)
		for dir := path.Dir(p.Path); p.newDir != "" && contains(p.newDir, dir); dir = path.Dir(dir) {
			if root.Remove(dir) != nil {
				break
			}
		}
	}
	return err
}

// Recheck implements Layer.
func (l *layer) Recheck(ctx context.Context, c Check) (out Outcome, moved []string, err error) {
	if err := l.mu.lock(ctx); err != nil {
		return out, nil, err
	}
	defer l.mu.Unlock()
	if l.gone {
		return out, nil, ErrLayerGone
	}
	turn := l.turn
	turn.Throwaway = true
	sub, err := l.e.open(ctx, turn, l.method, filepath.Dir(l.dir), false)
	if err != nil {
		return out, nil, err
	}
	defer sub.Close()
	sub.recheck, sub.extraRO = l, l.extraRO
	if err := sub.cleanGit(); err != nil {
		return out, nil, err
	}
	for _, rel := range c.Files {
		if err := sub.take(l, rel); err != nil {
			return out, nil, fmt.Errorf("sandbox: %s: %w", VisibleName(rel), err)
		}
	}
	now, err := l.changed(ctx, false)
	if err != nil {
		return out, nil, err
	}
	leave := l.sortPackages(ctx, now).without(c.Without)
	for i, dir := range c.Folders {
		o := overlay{lower: []string{filepath.Join(l.dir, "up", dir)}, dir: filepath.Join(sub.dir, fmt.Sprintf("folder%d", i)), at: filepath.Join(l.turn.Project, dir)}
		if err := makeOverlay(o.dir); err != nil {
			return out, nil, err
		}
		if err := l.hideLeft(ctx, dir, c.Links, leave, o); err != nil {
			return out, nil, err
		}
		sub.folders = append(sub.folders, o)
	}
	for i, dir := range c.Stays {
		// The project's folder lies below what the turn changed in it.
		o := overlay{lower: []string{filepath.Join(l.dir, "up", dir)}, dir: filepath.Join(sub.dir, fmt.Sprintf("stays%d", i)), at: filepath.Join(l.turn.Project, dir)}
		if !opaque(o.lower[0]) {
			o.lower = append(o.lower, sub.withClean(dir, o.at)...)
		}
		if err := makeOverlay(o.dir); err != nil {
			return out, nil, err
		}
		e := Entry{Path: dir}
		if err := l.lookIn(ctx, &e, leave); err != nil {
			return out, nil, err
		}
		if err := hideParts(o, e.hide); err != nil {
			return out, nil, err
		}
		sub.folders = append(sub.folders, o)
	}
	out, err = sub.Run(ctx, Command{Line: c.Line, Dir: c.Dir, Programs: c.Programs, Memory: c.Memory, Out: c.Out})
	if err == nil {
		moved = sub.index.moved(ctx, l.turn.Project)
	}
	return out, moved, err
}

// hideLeft takes what a copy of the folder leaves out from the view of a check.
// links are the links to other packages that stay.
func (l *layer) hideLeft(ctx context.Context, dir string, links []string, leave *leaving, o overlay) error {
	e := Entry{Path: dir}
	if err := l.lookIn(ctx, &e, leave); err != nil {
		return err
	}
	hide := e.hide
	for _, r := range e.Left {
		hide = append(hide, r.Path[len(dir)+1:])
	}
	for _, it := range e.links {
		if !hasString(links, path.Join(dir, it.path)) {
			hide = append(hide, it.path)
		}
	}
	return hideParts(o, hide)
}

// hideParts takes these paths of the top lower folder out of the view.
func hideParts(o overlay, hide []string) error {
	for _, rel := range hide {
		for i, c := range rel {
			if c != '/' {
				continue
			}
			fi, err := os.Lstat(filepath.Join(o.lower[0], rel[:i]))
			if err == nil {
				if err = os.Mkdir(filepath.Join(o.dir, "up", rel[:i]), fi.Mode().Perm()|0o700); errors.Is(err, os.ErrExist) {
					err = nil
				}
			}
			if err != nil {
				return err
			}
		}
		if err := unix.Mknod(filepath.Join(o.dir, "up", rel), unix.S_IFCHR, 0); err != nil {
			return err
		}
	}
	return nil
}

// copyFrom is take for a file of any size.
func (l *layer) copyFrom(from *layer, rel string) error {
	p := filepath.Join(from.dir, "up", rel)
	fi, err := os.Lstat(p)
	if err != nil {
		return err
	}
	if fi.Mode().Perm()&0o400 == 0 {
		_ = os.Chmod(p, fi.Mode().Perm()|0o400)
	}
	in, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	if got, err := in.Stat(); err != nil || !got.Mode().IsRegular() || !os.SameFile(fi, got) {
		return errReplaced
	}
	if err := l.makeParents(rel); err != nil {
		return err
	}
	out, err := os.OpenFile(filepath.Join(l.dir, "up", rel), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Chmod(fi.Mode().Perm()|0o600), out.Close())
}

// take copies one staged path of from into this fresh layer.
func (l *layer) take(from *layer, rel string) error {
	kind, _, err := from.look(rel)
	if err != nil {
		return err
	}
	src, dst := filepath.Join(from.dir, "up", rel), filepath.Join(l.dir, "up", rel)
	switch kind {
	case upFile:
		if safety.DependencyFolder(rel) != "" {
			return l.copyFrom(from, rel) // installed programs can be large
		}
		data, mode, err := from.readUp(rel)
		if err != nil {
			return err
		}
		return l.put(rel, data, mode)
	case upLink:
		target, err := os.Readlink(src)
		if err == nil {
			err = l.makeParents(rel)
		}
		if err != nil {
			return err
		}
		return os.Symlink(target, dst)
	case upGone:
		if !l.fingerprintOf(rel).exists {
			return nil
		}
		if err := l.makeParents(rel); err != nil {
			return err
		}
		return unix.Mknod(dst, unix.S_IFCHR, 0) // overlayfs' mark for a deleted file
	case upNone:
		return nil
	}
	return errNotRegular
}
