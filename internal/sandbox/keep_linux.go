package sandbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/SniksaX/Konsolai/internal/safety"
)

const (
	reasonGit      = "git metadata is never kept"
	reasonConflict = "you changed it in the project meanwhile"
	reasonLink     = "it became a link"
	reasonBadDir   = "a folder on its path became a link"
	reasonOutside  = "it is outside the project"
	reasonFolder   = "the plan names a folder, not a file"
	reasonName     = "its name has hidden characters"
	reasonBudget   = "too much was copied at once (over 256 MiB)"

	// maxKeepBytes bounds what one Keep holds in memory, both versions counted.
	maxKeepBytes = 256 << 20
)

// SetPlan implements Layer. Links in the project are resolved here, before the
// box can influence anything, so a planned link names the file it points to.
func (l *layer) SetPlan(files []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.plan, l.outside = nil, nil
	for _, f := range files {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		rel, ok := l.relative(f)
		switch {
		case !ok:
			l.outside = append(l.outside, Refusal{f, reasonOutside})
		case hasGitPart(rel):
			l.outside = append(l.outside, Refusal{f, reasonGit})
		case strings.HasSuffix(f, "/") || rel == "." || l.isProjectFolder(rel):
			l.outside = append(l.outside, Refusal{f, reasonFolder})
		case !hasString(l.plan, rel):
			l.plan = append(l.plan, rel)
		}
	}
	if l.gone {
		return
	}
	for _, rel := range l.plan {
		if kind, _, err := l.look(rel); err == nil && kind == upNone {
			l.base[rel] = l.fingerprintOf(rel)
		}
	}
}

func (l *layer) isProjectFolder(rel string) bool {
	fi, err := os.Lstat(filepath.Join(l.turn.Project, rel))
	return err == nil && fi.IsDir()
}

// relative turns a project path into the physical path below the project root.
func (l *layer) relative(p string) (string, bool) {
	if strings.HasPrefix(p, "~/") {
		p = filepath.Join(l.e.home, p[2:])
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(l.turn.Project, p)
	}
	rel, err := filepath.Rel(l.turn.Project, safety.ResolvePhysical(p))
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	return rel, true
}

// hasGitPart also matches other spellings: a file system that ignores case
// opens .git for them.
func hasGitPart(rel string) bool {
	for _, part := range strings.Split(rel, "/") {
		if strings.EqualFold(part, ".git") {
			return true
		}
	}
	return false
}

// pending is a change that passed every check and can be written.
type pending struct {
	Change
	fp   fingerprint
	mode os.FileMode
	// oldMode, wrote and newDir help to take the change back: the mode before,
	// the file that write made, and the first folder it had to make.
	oldMode os.FileMode
	wrote   fingerprint
	newDir  string
}

// verdict is what prepare decided: write it, hold it, refuse it, or nothing
// to do when all fields are empty.
type verdict struct {
	write        *pending
	held, refuse string
	// show is Held.Show, and late Held.Late.
	show string
	late bool
}

// prepare reads both versions of a path and decides. It writes nothing.
func (l *layer) prepare(root *os.Root, rel string, r KeepRequest) verdict {
	no := func(err error) verdict { return verdict{refuse: err.Error()} }
	if hasGitPart(rel) {
		return verdict{refuse: reasonGit}
	}
	if hidesText(rel) {
		return verdict{refuse: reasonName}
	}
	kind, _, err := l.look(rel)
	if err != nil {
		return no(err)
	}
	switch kind {
	case upNone:
		return verdict{}
	case upLink:
		return verdict{refuse: reasonLink}
	case upBadDir:
		return verdict{refuse: reasonBadDir}
	case upDir:
		return verdict{refuse: "it became a folder"}
	case upSpecial:
		return verdict{refuse: "it became a pipe, a socket or a device"}
	}
	old, err := readProject(root, rel)
	if kind == upGone && errors.Is(err, errIsFolder) {
		return verdict{}
	}
	if err != nil {
		return no(err)
	}
	p := &pending{fp: old.fp, mode: 0o666 &^ umask()}
	p.Path, p.Existed, p.Before = rel, old.fp.exists, old.data
	if old.fp.exists {
		p.mode = old.mode
	}
	oldMode := p.mode
	p.oldMode = oldMode
	if kind == upGone {
		if !old.fp.exists {
			return verdict{}
		}
		p.Deleted = true
	} else {
		data, mode, err := l.readUp(rel)
		if err != nil {
			return no(err)
		}
		p.After = data
		// Only "can be run" is taken over; the other bits stay the project's.
		if mode&0o100 != 0 {
			p.mode |= 0o111&(p.mode>>2) | 0o100
		} else {
			p.mode &^= 0o111
		}
		if old.fp.exists && bytes.Equal(old.data, data) && p.mode == oldMode {
			return verdict{}
		}
	}
	if l.conflict(rel, old.fp) {
		return verdict{refuse: reasonConflict}
	}
	hidden := p.describe(oldMode, p.mode)
	never, reason := l.classify(l.writeClass, rel, old.data, p.After)
	if never {
		return verdict{refuse: reason}
	}
	show, late := "", false
	if kind == upFile && safety.IsPackageLock(path.Base(rel)) && safety.DependencyFolder(rel) == "" && l.leftOnline(rel) {
		// What it lists says more than its diff, which is mostly too long.
		if _, hidden, show = l.readLock(rel, old.data, p.After); reason != "" && show != "" {
			show = p.Diff + "\n" + show
		}
	}
	switch {
	case reason == "":
		reason = hidden
	case hidden != "":
		reason += "; " + hidden // so nobody takes it for a normal diff
	default:
		late = !safety.GitHook(rel)
	}
	if reason != "" && !r.known[rel] {
		if !r.agreed(rel, p.Approval) {
			return verdict{write: p, held: reason, show: show, late: late}
		}
	}
	return verdict{write: p}
}

// agreed reports whether the user said yes to this version of a held file.
func (r KeepRequest) agreed(rel, approval string) bool {
	return r.Approved[rel] == approval || r.Shown[rel] == approval
}

// umask reads the mask of this process. Asking the kernel with umask(2) would
// change it for a moment.
func umask() os.FileMode {
	b, _ := os.ReadFile("/proc/self/status")
	_, rest, _ := strings.Cut(string(b), "\nUmask:")
	line, _, _ := strings.Cut(rest, "\n")
	n, err := strconv.ParseUint(strings.TrimSpace(line), 8, 32)
	if err != nil {
		return 0o022
	}
	return os.FileMode(n) & 0o777
}

// conflict reports whether the project's version is not the one the box
// started from.
func (l *layer) conflict(rel string, now fingerprint) bool { return l.was(rel) != now }

// classify applies the rules edit_file and write_file have for files that run
// code later.
func (l *layer) classify(at func(string) (safety.WriteClass, string), rel string, before, after []byte) (never bool, reason string) {
	class, why := at(filepath.Join(l.turn.Project, rel))
	if _, cleaned := l.cleanAt(rel); class == safety.WriteNever || cleaned {
		return true, reasonGit
	}
	if strings.EqualFold(path.Base(rel), "package.json") {
		sensitive, what, err := safety.PackageJSONChange(string(before), string(after))
		switch {
		case err != nil:
			return false, "this file can run code later: package.json is not valid JSON"
		case sensitive:
			// The text comes from the file, so it may not look like Konsolai's.
			return false, "this file runs code later: package.json " + VisibleName(strings.ReplaceAll(what, "\n", "; "))
		}
		return false, ""
	}
	if class == safety.WriteConfirm {
		return false, why
	}
	return false, ""
}

func (l *layer) writeClass(p string) (safety.WriteClass, string) {
	return safety.ClassifyWriteAt(l.turn.Project, p, l.turn.ExtraSensitive)
}

var errNoRecord = errors.New("sandbox: a KeepRequest needs Record")

// Keep implements Layer.
func (l *layer) Keep(ctx context.Context, r KeepRequest) (Report, error) {
	var rep Report
	if err := l.mu.lock(ctx); err != nil {
		return rep, err
	}
	defer l.mu.Unlock()
	if l.gone {
		return rep, ErrLayerGone
	}
	if r.Record == nil {
		return rep, errNoRecord
	}
	rep.Refused = append(rep.Refused, l.outside...)
	l.outside = nil
	err := l.copyOut(ctx, l.plan, r, &rep, true)
	return rep, err
}

// copyOut applies prepare's verdict to each path. drop removes a refused file
// from the layer, so later commands work with the project's version again. The
// layer is changed only at the end: one path can stand in the way of another.
func (l *layer) copyOut(ctx context.Context, rels []string, r KeepRequest, rep *Report, drop bool) (err error) {
	root, err := os.OpenRoot(l.turn.Project)
	if err != nil {
		return err
	}
	defer root.Close()
	var settled []string
	defer func() {
		for _, rel := range settled {
			dropped, refreshErr := l.refresh(rel)
			if dropped != "" {
				rep.Refused = append(rep.Refused, Refusal{dropped, "it took the place of a folder"})
			}
			err = errors.Join(err, refreshErr)
		}
	}()
	used := 0
	for _, rel := range rels {
		if err := ctx.Err(); err != nil {
			return err
		}
		v := l.prepare(root, rel, r)
		if v.write != nil {
			if used += len(v.write.Before) + len(v.write.After); used > maxKeepBytes {
				v = verdict{refuse: reasonBudget}
			}
		}
		kind, _, _ := l.look(rel)
		switch {
		case v.refuse != "":
			rep.Refused = append(rep.Refused, Refusal{rel, v.refuse})
			// A folder that took the file's place can hold other staged work.
			if drop && (kind != upDir || l.was(rel).exists) {
				settled = append(settled, rel)
			}
		case v.held != "":
			rep.Held = append(rep.Held, Held{Change: v.write.Change, Reason: v.held, Show: v.show, Late: v.late})
		case v.write != nil:
			if err := commit(root, v.write, r.Record); err != nil {
				rep.Refused = append(rep.Refused, Refusal{rel, err.Error()})
				if !drop {
					continue
				}
			} else {
				rep.Kept = append(rep.Kept, v.write.Change)
			}
			settled = append(settled, rel)
		case kind == upFile && !l.mirror[rel]:
			settled = append(settled, rel) // touched but not changed
		}
	}
	return nil
}

// commit records a change and writes it. The record comes first, so no file
// changes without a snapshot and a diff.
func commit(root *os.Root, p *pending, record func(Change) error) error {
	if err := record(p.Change); err != nil {
		return fmt.Errorf("its change could not be recorded: %w", err)
	}
	return write(root, p)
}

var errConflict = errors.New(reasonConflict)

// unchanged checks the project's version once more, right before the write.
func unchanged(root *os.Root, p *pending) error {
	if err := checkParents(root, p.Path); err != nil {
		return err
	}
	var now fingerprint
	fi, err := root.Lstat(p.Path)
	if err == nil {
		now = fingerprintFrom(fi)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if now != p.fp {
		return errConflict
	}
	return nil
}

func write(root *os.Root, p *pending) error {
	if p.Deleted {
		if err := unchanged(root, p); err != nil {
			return err
		}
		return root.Remove(p.Path)
	}
	if err := checkParents(root, p.Path); err != nil {
		return err
	}
	dir := path.Dir(p.Path)
	for d := dir; d != "."; d = path.Dir(d) {
		if _, err := root.Lstat(d); err == nil {
			break
		}
		p.newDir = d
	}
	if err := root.MkdirAll(dir, 0o777); err != nil {
		return err
	}
	defer func() {
		if fi, err := root.Lstat(p.Path); err == nil {
			p.wrote = fingerprintFrom(fi)
		}
	}()
	if p.Link != "" {
		if err := unchanged(root, p); err != nil {
			return err
		}
		return root.Symlink(p.Link, p.Path)
	}
	var id [8]byte
	_, _ = rand.Read(id[:])
	tmp := path.Join(dir, ".konsolai-keep-"+hex.EncodeToString(id[:]))
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(p.After)
	if err == nil {
		err = f.Chmod(p.mode)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = unchanged(root, p)
	}
	if err == nil {
		err = place(root, tmp, p.Path, p.fp.exists)
	}
	if err != nil {
		_ = root.Remove(tmp)
	}
	return err
}

// place moves a finished file to its name. A new file never replaces one that
// appeared meanwhile.
func place(root *os.Root, tmp, name string, replace bool) error {
	if !replace {
		err := root.Link(tmp, name)
		if err == nil {
			return root.Remove(tmp)
		}
		if errors.Is(err, os.ErrExist) {
			return errConflict
		}
		// This file system has no hard links.
	}
	return root.Rename(tmp, name)
}

// Leftovers implements Layer.
func (l *layer) Leftovers(ctx context.Context) ([]Entry, Packages, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.gone {
		return nil, Packages{}, ErrLayerGone
	}
	l.tracked = nil // the user can have changed it meanwhile
	sorted, all, err := l.sortedScan(ctx)
	if err != nil {
		return nil, Packages{}, err
	}
	var out []Entry
	git := map[string]bool{}
	for _, e := range all {
		if !hasGitPart(e.Path) {
			out = append(out, e)
			continue
		}
		// One line per repository. git refreshes its index on a plain status,
		// which is not worth a line.
		i := gitPartEnd(e.Path)
		if repo := e.Path[:i]; e.Path != repo+"/index" && !git[repo] {
			git[repo] = true
			out = append(out, Entry{Path: repo, Kind: Changed, Never: true, Reason: reasonGit})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	var plain []string
	for _, e := range out {
		if e.Kind == Added && !e.Never && !e.RunsCode && !e.Install && !e.Other {
			plain = append(plain, e.Path)
		}
	}
	sorted.Built = l.builtFrom(plain)
	return out, sorted.Packages, nil
}

// sortedScan is scan with wholeFolders, without tool caches and planned files,
// and with everything in folders of packages sorted.
func (l *layer) sortedScan(ctx context.Context) (*sorting, []Entry, error) {
	now, err := l.changed(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	sorted := l.sortPackages(ctx, now)
	files, err := l.scan(ctx, "")
	if err != nil {
		return nil, nil, err
	}
	files = slices.DeleteFunc(sorted.keep(ctx, files), func(e Entry) bool { return hasString(l.plan, e.Path) })
	all, err := l.wholeFolders(ctx, files, nil)
	if err != nil {
		return nil, nil, err
	}
	files, all, count := sorted.stay(files, all, nil)
	if err := sorted.place(ctx, files, all, count); err != nil {
		return nil, nil, err
	}
	return sorted, all, l.builtFolders(ctx, all, sorted.without(nil))
}

// leftOnline reports a staged file that is as a command with network left it.
func (l *layer) leftOnline(rel string) bool {
	_, stamp := l.origin(rel, upFile)
	return l.isOnline(rel, stamp)
}

// gitPartEnd is where the first .git part of rel ends.
func gitPartEnd(rel string) int {
	end := 0
	for _, part := range strings.Split(rel, "/") {
		end += len(part)
		if strings.EqualFold(part, ".git") {
			return end
		}
		end++
	}
	return len(rel)
}

// KeepLeftovers implements Layer.
func (l *layer) KeepLeftovers(ctx context.Context, names []string, r KeepRequest) (Report, error) {
	var rep Report
	if err := l.mu.lock(ctx); err != nil {
		return rep, err
	}
	defer l.mu.Unlock()
	if l.gone {
		return rep, ErrLayerGone
	}
	if r.Record == nil {
		return rep, errNoRecord
	}
	sorted, all, err := l.sortedScan(ctx)
	if err != nil {
		return rep, err
	}
	leave := sorted.without(r.Without)
	if r.Packages {
		r.known = map[string]bool{}
		for rel := range sorted.part {
			r.known[rel] = safety.DependencyFolder(rel) != ""
		}
	}
	var files, folders, linked []string
	var links, last, list []Entry
	count := map[string]int{}
	for _, e := range all {
		if !chosen(names, e.Path) {
			continue
		}
		if e.Kind == Folder {
			switch {
			case e.Links > 0:
				linked = append(linked, e.Path)
			case e.Built != nil && !e.Built.approve(r, leave, &rep):
			default:
				folders = append(folders, e.Path)
			}
			continue
		}
		list = append(list, e)
		if !e.Never {
			count[e.Group]++
		}
	}
	for top, n := range count {
		if n > MaxFolderFiles {
			rep.Refused = append(rep.Refused, Refusal{top, tooManyFiles(n)})
		}
	}
	for _, e := range list {
		if count[e.Group] > MaxFolderFiles {
			continue
		}
		switch {
		case e.Never:
			rep.Refused = append(rep.Refused, Refusal{e.Path, e.Reason})
		case e.Links > 0:
			last = append(last, e)
		case e.Kind == Linked:
			links = append(links, e)
		default:
			files = append(files, e.Path)
		}
	}
	if err := l.copyOut(ctx, files, r, &rep, false); err != nil {
		return rep, err
	}
	// Links come after the files: their targets then exist and can be checked.
	if err := l.copyLinks(links, r, &rep); err != nil || len(folders)+len(linked)+len(last) == 0 {
		return rep, err
	}
	root, err := os.OpenRoot(l.turn.Project)
	if err != nil {
		return rep, err
	}
	defer root.Close()
	for _, dir := range folders {
		if err := l.keepFolder(ctx, root, dir, leave, r, &rep); err != nil {
			return rep, err
		}
	}
	// Links to other packages come last of all, when it is known which packages
	// are in the project.
	if r.Approved == nil {
		// What runs code is only held here, so that all of it is asked at once.
		err := l.copyLinks(slices.DeleteFunc(slices.Clone(last), func(e Entry) bool { return !e.RunsCode || r.known[e.Path] }), r, &rep)
		if err != nil {
			return rep, err
		}
		if len(rep.Held) > 0 {
			rep.Waiting = append(rep.Waiting, linked...)
			for _, e := range last {
				if !e.RunsCode || r.known[e.Path] {
					rep.Waiting = append(rep.Waiting, e.Path)
				}
			}
			return rep, nil
		}
	}
	var later []string
	for _, e := range last {
		later = append(later, e.Path)
	}
	if err := l.keepLinked(ctx, root, linked, later, leave, r, &rep); err != nil {
		return rep, err
	}
	return rep, l.copyLinks(last, r, &rep)
}

func chosen(names []string, rel string) bool {
	for _, n := range names {
		n = path.Clean(n)
		if n == rel || strings.HasPrefix(rel, n+"/") || n == "." && !strings.Contains(rel, "/") {
			return true
		}
	}
	return false
}

func (l *layer) copyLinks(links []Entry, r KeepRequest, rep *Report) error {
	root, err := os.OpenRoot(l.turn.Project)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, e := range links {
		v := l.prepareLink(root, e)
		p, refuse := v.write, v.refuse
		if refuse == "" && e.RunsCode && !r.known[e.Path] && r.Approved[e.Path] != p.Approval {
			rep.Held = append(rep.Held, Held{Change: p.Change, Reason: e.Reason})
			continue
		}
		if refuse == "" && e.Links > 0 {
			if why := l.future(nil, nil, nil).dangles(e.Path, p.Link); why != "" {
				rep.Links = append(rep.Links, Refusal{e.Path, why})
				continue
			}
		}
		if refuse == "" {
			if err := commit(root, p, r.Record); err != nil {
				refuse = err.Error()
			}
		}
		if refuse != "" {
			rep.Refused = append(rep.Refused, Refusal{e.Path, refuse})
			continue
		}
		rep.Kept = append(rep.Kept, p.Change)
		if _, err := l.refresh(e.Path); err != nil {
			return err
		}
	}
	return nil
}

// prepareLink is prepare for a new link.
func (l *layer) prepareLink(root *os.Root, e Entry) verdict {
	target, err := os.Readlink(filepath.Join(l.dir, "up", e.Path))
	if err != nil {
		return verdict{refuse: err.Error()}
	}
	p := &pending{Change: Change{Path: e.Path, Link: target, AfterHash: hashOf([]byte(target)), Approval: hashOf([]byte("link\x00" + target)),
		Diff: "new link\n--- /dev/null\n+++ b/" + e.Path + "\n@@ -0,0 +1 @@\n+" + target + "\n"}}
	if why := l.badLink(e.Path, target); why != "" {
		return verdict{refuse: why}
	}
	if l.fingerprintOf(e.Path).exists {
		return verdict{refuse: "a link cannot replace a file of the project"}
	}
	if err := unchanged(root, p); err != nil {
		return verdict{refuse: err.Error()}
	}
	v := verdict{write: p}
	if e.RunsCode {
		v.held = e.Reason
	}
	return v
}

// badLink allows only a relative link that stays in the project, both as
// written and after every link of the project on its way is followed.
func (l *layer) badLink(rel, target string) string {
	const leaves = "the link points outside the project"
	if target == "" || filepath.IsAbs(target) {
		return leaves
	}
	if hidesText(target) {
		return reasonName
	}
	// "a/link/../x" follows the link before it goes up, so its text does not
	// say where it leads, and a link kept later could still change that.
	if upAfterName(target) {
		return "the link goes through a folder and back up"
	}
	to := path.Join(path.Dir(rel), target)
	if !filepath.IsLocal(to) {
		return leaves
	}
	if hasGitPart(to) {
		return "the link points into git metadata"
	}
	real := safety.ResolvePhysical(filepath.Join(l.turn.Project, path.Dir(rel)) + "/" + target)
	if !contains(l.turn.Project, real) {
		return leaves
	}
	if r, err := filepath.Rel(l.turn.Project, real); err != nil || hasGitPart(r) {
		return "the link points into git metadata"
	}
	return ""
}

// upAfterName reports a ".." behind a name in the target of a link.
func upAfterName(target string) bool {
	named := false
	for _, part := range strings.Split(target, "/") {
		if part == ".." && named {
			return true
		}
		named = named || part != ".." && part != "." && part != ""
	}
	return false
}

// scan lists every file below dir that differs between layer and project.
func (l *layer) scan(ctx context.Context, dir string) ([]Entry, error) {
	var out []Entry
	classes := safety.NewWriteClassifier(l.turn.Project, l.turn.ExtraSensitive)
	up := func(rel string) string { return filepath.Join(l.dir, "up", rel) }
	real := func(rel string) string { return filepath.Join(l.turn.Project, rel) }
	// foreign says the project has no real folder at dir (a link, for
	// instance), so nothing below it may be read there.
	add := func(rel string, kind Kind, foreign bool) {
		e := Entry{Path: rel, Kind: kind}
		switch {
		case hidesText(rel):
			e.Never, e.Reason = true, reasonName
		case hasGitPart(rel):
			e.Never, e.Reason = true, reasonGit
		case kind == Special:
			e.Never, e.Reason = true, "it is a pipe, a socket or a device"
		default:
			var before, after []byte
			if strings.EqualFold(path.Base(rel), "package.json") {
				if !foreign {
					before, _ = readSmall(real(rel))
				}
				after, _ = readSmall(up(rel))
			}
			e.Never, e.Reason = l.classify(classes.At, rel, before, after)
			e.RunsCode = !e.Never && e.Reason != ""
			if kind == Linked && !e.Never {
				target, _ := os.Readlink(up(rel))
				if e.Reason == "" && (safety.CodeRunningFolder(rel, l.turn.ExtraSensitive) || strings.EqualFold(path.Base(rel), "package.json")) {
					e.RunsCode, e.Reason = true, "everything behind this link runs code later: "+target
				}
				if why := l.badLink(rel, target); why != "" {
					e.Never, e.RunsCode, e.Reason = true, false, why
				} else if _, ok := otherPackage(rel, target); ok {
					e.Links = 1
				}
			}
		}
		out = append(out, e)
	}
	// deleted lists what a removed file or folder was in the project.
	deleted := func(rel string) error {
		fi, err := os.Lstat(real(rel))
		if err != nil {
			return nil
		}
		if !fi.IsDir() {
			if l.was(rel).exists {
				add(rel, Deleted, false)
			}
			return nil
		}
		return filepath.WalkDir(real(rel), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return ctx.Err()
			}
			r, err := filepath.Rel(l.turn.Project, p)
			// A file the box never saw is the user's, not a deletion.
			if err == nil && l.was(r).exists {
				add(r, Deleted, false)
			}
			return ctx.Err()
		})
	}
	var walk func(dir string, hiding, foreign bool) error
	walk = func(dir string, hiding, foreign bool) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := accessible(up(dir)); err != nil {
			return err
		}
		if fi, err := os.Lstat(real(dir)); err != nil || !fi.IsDir() {
			foreign = true
		}
		hiding = hiding || dir != "" && opaque(up(dir))
		list, err := os.ReadDir(up(dir))
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, d := range list {
			seen[d.Name()] = true
			rel := path.Join(dir, d.Name())
			if len(up(rel)) >= unix.PathMax-256 || len(real(rel)) >= unix.PathMax-256 {
				out = append(out, Entry{Path: dir, Kind: Special, Never: true, Reason: reasonTooLong})
				return nil
			}
			fi, err := os.Lstat(up(rel))
			if err != nil {
				return err
			}
			was, wasErr := os.FileInfo(nil), os.ErrNotExist
			if !foreign {
				was, wasErr = os.Lstat(real(rel))
			}
			switch mode := fi.Mode(); {
			case mode.IsDir():
				if wasErr == nil && !was.IsDir() {
					add(rel, Deleted, false)
				}
				if err := walk(rel, hiding, foreign); err != nil {
					return err
				}
			case mode.IsRegular():
				switch {
				case wasErr != nil:
					add(rel, Added, foreign)
				case !sameFile(up(rel), real(rel)) || fi.Mode()&0o100 != was.Mode()&0o100:
					add(rel, Changed, foreign)
				}
			case mode&os.ModeSymlink != 0:
				a, _ := os.Readlink(up(rel))
				if b, err := os.Readlink(real(rel)); foreign || err != nil || a != b {
					add(rel, Linked, foreign)
				}
			case mode&os.ModeCharDevice != 0 && fi.Sys().(*syscall.Stat_t).Rdev == 0:
				if foreign {
					continue
				}
				if err := deleted(rel); err != nil {
					return err
				}
			default:
				add(rel, Special, foreign)
			}
		}
		if !hiding || foreign {
			return nil
		}
		old, err := os.ReadDir(real(dir))
		if err != nil {
			return nil
		}
		for _, d := range old {
			if !seen[d.Name()] {
				if err := deleted(path.Join(dir, d.Name())); err != nil {
					return err
				}
			}
		}
		return nil
	}
	err := walk(dir, false, false)
	return out, err
}

func readSmall(p string) ([]byte, error) {
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, errNotRegular
	}
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readCapped(f, fi)
}

// Sync implements Layer.
func (l *layer) Sync(paths ...string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.gone {
		return nil
	}
	return l.sync(paths)
}

func (l *layer) sync(paths []string) error {
	for _, p := range paths {
		rel, ok := l.relative(p)
		if !ok || rel == "." {
			continue
		}
		if _, err := l.refresh(rel); err != nil {
			return err
		}
	}
	return nil
}
