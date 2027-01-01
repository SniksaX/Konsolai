package sandbox

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/safety"
)

// maxExtraNames is how many files of a folder an Extra names.
const maxExtraNames = 200

// extras says which staged files are in which Extra.
type extras struct {
	// of has the key of each file: a folder, a file, or testLeft. fold are the
	// folders that the project does not have, which are kept as a whole.
	of      map[string]string
	fold    map[string]bool
	ignored map[string]bool
}

// testLeft is the key of what test commands left. No path is like it.
const testLeft = "\x00"

// findExtras looks for build output and for what test commands left. files is a
// scan. A folder is build output when it has the name of one, git tracks nothing
// in it and no file tool wrote there. It must be new, or one that only programs
// fill: one that git ignores or that has a name like .next.
func (l *layer) findExtras(ctx context.Context, files []Entry) (*extras, error) {
	x := &extras{of: map[string]string{}, fold: map[string]bool{}, ignored: map[string]bool{}}
	isNew := map[string]bool{} // each folder that can be one
	folders := map[string][]string{}
	var infos []string
	for _, e := range files {
		if e.Never && hasGitPart(e.Path) {
			continue
		}
		if dirs := l.buildFolders(e.Path); len(dirs) > 0 {
			folders[e.Path] = dirs
			for _, dir := range dirs {
				if _, known := isNew[dir]; !known {
					_, err := os.Lstat(filepath.Join(l.turn.Project, dir))
					isNew[dir] = errors.Is(err, os.ErrNotExist)
				}
			}
		} else if strings.HasSuffix(e.Path, ".tsbuildinfo") && e.Kind != Deleted && !l.named[e.Path] {
			infos = append(infos, e.Path)
		}
	}
	ask := make([]string, 0, len(isNew))
	for dir := range isNew {
		ask = append(ask, dir)
	}
	slices.Sort(ask)
	var err error
	if x.ignored, err = l.ignoredFolders(ctx, ask); err != nil {
		return nil, err
	}
	fills := map[string]bool{} // a program put something in it
	at := func(rel string) string {
		for _, dir := range folders[rel] {
			if isNew[dir] || x.ignored[dir] || safety.OnlyBuilt(dir) {
				return dir
			}
		}
		return ""
	}
	moved := l.movedAway(files, at)
	own := map[string]bool{} // it holds what was a file of the project
	for _, e := range files {
		dir := at(e.Path)
		if dir == "" || e.Kind == Deleted {
			continue
		}
		fills[dir] = true
		if !own[dir] && !safety.OnlyBuilt(dir) && moved(e.Path) {
			own[dir] = true
		}
	}
	for _, e := range files {
		if dir := at(e.Path); dir != "" && fills[dir] && !own[dir] {
			x.of[e.Path] = dir
			x.fold[dir] = isNew[dir]
		}
	}
	if len(infos) > 0 {
		tracked := repo.Tracked(ctx, l.turn.Project, infos)
		for _, rel := range infos {
			if !tracked[rel] && !moved(rel) {
				x.of[rel] = rel
			}
		}
	}
	tries, err := l.scratchFiles(ctx, files)
	if err != nil {
		return nil, err
	}
	for _, e := range files {
		if tries[e.Path] && x.of[e.Path] == "" && !moved(e.Path) {
			x.of[e.Path] = testLeft
			continue
		}
		if e.Kind != Added || x.of[e.Path] != "" || l.named[e.Path] || l.top(e.Path) != "" {
			continue
		}
		fi, err := os.Lstat(filepath.Join(l.dir, "up", e.Path))
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		cmd := ""
		if id := l.madeBy(fingerprintFrom(fi)); id > 0 && !l.ran[id-1].network {
			cmd = l.ran[id-1].line
		}
		if (safety.TestLeftover(e.Path, cmd) || l.cookieFile(e.Path)) && !moved(e.Path) {
			x.of[e.Path] = testLeft
		}
	}
	return x, ctx.Err()
}

// scratchFiles are the files in a new scratch folder that one yes can keep together: text
// and databases. What needs a yes of its own, such as a program or a file with invisible
// characters, stays a question.
func (l *layer) scratchFiles(ctx context.Context, files []Entry) (map[string]bool, error) {
	if _, err := os.Lstat(filepath.Join(l.turn.Project, safety.ScratchFolder)); !errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	root, err := os.OpenRoot(l.turn.Project)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var list []Held
	used := 0
	for _, e := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if e.Kind != Added || e.Never || !safety.InScratch(e.Path) {
			continue
		}
		if v := l.prepare(root, e.Path, KeepRequest{}); v.write != nil {
			if used += len(v.write.After); used > maxKeepBytes {
				break // the rest is judged like every other file
			}
			list = append(list, Held{Change: v.write.Change, Reason: v.held})
		}
	}
	data, tries := Databases(list), map[string]bool{}
	for _, h := range list {
		if h.Reason == "" || data[h.Path] != "" {
			tries[h.Path] = true
		}
	}
	return tries, nil
}

// buildFolders are the folders above rel that can be build output, the topmost
// first. What a build puts into a folder of packages in there belongs to it.
func (l *layer) buildFolders(rel string) (out []string) {
	inside := rel
	if dep := safety.DependencyFolder(rel); dep != "" {
		inside = dep
	}
	for _, dir := range safety.BuildFolders(inside) {
		if tracked, known := l.tracked[dir]; known && !tracked && !hidesText(dir) && !safety.CodeRunningFolder(dir, l.turn.ExtraSensitive) {
			out = append(out, dir)
		}
	}
	return out
}

// movedAway returns a test for a file that can be one of the project which a
// command moved: another one with its content is gone, or one with its name and
// half of its lines. Such a file is never left out without a question, because
// then it would be nowhere.
func (l *layer) movedAway(files []Entry, at func(string) string) func(rel string) bool {
	names, sizes := map[string][]string{}, map[int64][]string{}
	for _, e := range files {
		if e.Kind != Deleted || at(e.Path) != "" || safety.DependencyFolder(e.Path) != "" {
			continue
		}
		names[path.Base(e.Path)] = append(names[path.Base(e.Path)], e.Path)
		if fi, err := os.Lstat(filepath.Join(l.turn.Project, e.Path)); err == nil && fi.Mode().IsRegular() && fi.Size() > 0 {
			sizes[fi.Size()] = append(sizes[fi.Size()], e.Path)
		}
	}
	return func(rel string) bool {
		up := filepath.Join(l.dir, "up", rel)
		if slices.ContainsFunc(names[path.Base(rel)], func(gone string) bool { return halfOf(filepath.Join(l.turn.Project, gone), up) }) {
			return true
		}
		fi, err := os.Lstat(up)
		if err != nil || !fi.Mode().IsRegular() {
			return false
		}
		return slices.ContainsFunc(sizes[fi.Size()], func(gone string) bool { return sameFile(up, filepath.Join(l.turn.Project, gone)) })
	}
}

// halfOf reports whether at least half of the lines of the file old are in now.
// It also says so when it cannot read one of them as text.
func halfOf(old, now string) bool {
	a, errA := readSmall(old)
	b, errB := readSmall(now)
	if errA != nil || errB != nil || !isText(a) || !isText(b) {
		return true
	}
	has := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		has[strings.TrimSpace(line)] = true
	}
	all, found := 0, 0
	for _, line := range strings.Split(string(a), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			if all++; has[line] {
				found++
			}
		}
	}
	return 2*found >= all
}

// cookieFile reports the format in which curl and wget store cookies.
func (l *layer) cookieFile(rel string) bool {
	b, _ := readSmall(filepath.Join(l.dir, "up", rel))
	return bytes.HasPrefix(b, []byte("# Netscape HTTP Cookie File")) || bytes.HasPrefix(b, []byte("# HTTP Cookie File"))
}

// group makes one Extra for each key. all is the scan after wholeFolders, and
// offer looks at one file of it.
func (x *extras) group(ctx context.Context, l *layer, all []Entry, offer func(Entry) verdict) ([]Extra, error) {
	if x == nil {
		return nil, nil
	}
	var out []Extra
	at := map[string]int{}
	made := map[string]map[int]int{}
	for i := range all {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		e := &all[i]
		key := x.key(*e)
		if key == "" {
			continue
		}
		n, ok := at[key]
		if !ok {
			n = len(out)
			at[key], made[key] = n, map[int]int{}
			out = append(out, Extra{Folder: strings.TrimPrefix(key, testLeft), Ignored: x.ignored[key]})
		}
		g := &out[n]
		if e.Kind == Folder {
			if err := l.lookThrough(ctx, e, g, made[key]); err != nil {
				return nil, err
			}
			continue
		}
		left := func(why string) {
			g.Left++
			g.Refused = append(g.Refused, Refusal{e.Path, why})
		}
		if e.Never {
			left(e.Reason)
			continue
		}
		v := offer(*e)
		if v.write == nil {
			if v.refuse != "" {
				left(v.refuse)
			}
			continue
		}
		h := Held{Change: v.write.Change, Extra: true}
		g.Offers = append(g.Offers, h)
		if h.Deleted {
			g.add(h.Path, h.Diff, false)
			continue
		}
		g.add(h.Path, h.Headed(), h.Link != "" || noDiff(h.After))
		if fi, err := os.Lstat(filepath.Join(l.dir, "up", h.Path)); err == nil {
			made[key][l.madeBy(fingerprintFrom(fi))]++
		}
	}
	for key, n := range at {
		g := &out[n]
		if id := mostOf(made[key]); id > 0 {
			g.Command, g.Network = l.ran[id-1].line, l.ran[id-1].network
		}
		if len(g.Offers) > MaxFolderFiles {
			g.Why, g.Offers = tooManyFiles(len(g.Offers)), nil
		} else if g.Files == 0 {
			g.Why = "nothing of it can be copied"
		}
	}
	slices.SortFunc(out, func(a, b Extra) int {
		if (a.Folder == "") != (b.Folder == "") {
			if a.Folder == "" {
				return 1 // what tests left comes last
			}
			return -1
		}
		return strings.Compare(a.Folder, b.Folder)
	})
	return out, nil
}

// key is the Extra of an entry, or "". A folder that git ignores and that has a
// folder of build output in it stays a question of its own.
func (x *extras) key(e Entry) string {
	if x == nil {
		return ""
	}
	if e.Kind != Folder {
		return x.of[e.Path]
	}
	if x.fold[e.Path] {
		return e.Path
	}
	return ""
}

func (g *Extra) add(rel, diff string, hidden bool) {
	g.Files++
	named := g.Folder == "" || len(g.Names) < maxExtraNames
	if named {
		g.Names = append(g.Names, rel)
	}
	switch {
	case hidden:
		g.NoDiff++
	case named && len(g.Diff)+len(diff) <= maxBuiltDiff:
		g.Diff += diff
	}
}

// noDiff reports a new content that a diff cannot show, or not as it is.
func noDiff(data []byte) bool {
	if !isText(data) || len(data) > maxDiffBytes {
		return true
	}
	_, hidden := markDiff(wholeDiff("x", "", string(data)))
	return hidden != ""
}

// lookThrough counts what is in a new folder of build output. It is remembered as
// long as the folder does not change.
func (l *layer) lookThrough(ctx context.Context, e *Entry, g *Extra, made map[int]int) error {
	g.Entry, g.Left, g.Refused = e, len(e.Left), e.Left
	e.Extra = true
	found, ok := l.through[e.Path]
	if !ok || found.version != e.Version {
		found = through{version: e.Version, made: map[int]int{}}
		out := map[string]bool{}
		for _, r := range e.Left {
			out[r.Path] = true
		}
		for _, rel := range e.hide {
			out[path.Join(e.Path, rel)] = true
		}
		top := filepath.Join(l.dir, "up", e.Path)
		err := filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
			if err = errors.Join(err, ctx.Err()); err != nil || p == top {
				return err
			}
			rel := path.Join(e.Path, p[len(top)+1:])
			if covers(out, rel) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			fi, err := d.Info()
			if err != nil || d.IsDir() || isDeletedMark(fi) {
				return err
			}
			found.made[l.madeBy(fingerprintFrom(fi))]++
			if !fi.Mode().IsRegular() || fi.Size() > maxDiffBytes {
				found.add(rel, "", true)
				return nil
			}
			data, _, err := l.readUp(rel)
			if err != nil {
				return err
			}
			c := Change{Path: rel, After: data}
			_ = c.describe(0o644, 0o644)
			found.add(rel, Held{Change: c}.Headed(), noDiff(data))
			return nil
		})
		if err != nil {
			return err
		}
		l.through[e.Path] = found
	}
	g.Files, g.NoDiff, g.Names, g.Diff = found.Files, found.NoDiff, found.Names, found.Diff
	e.Files = found.Files
	for id, n := range found.made {
		made[id] += n
	}
	return nil
}

// through is what lookThrough found in one version of a folder.
type through struct {
	Extra
	version string
	made    map[int]int
}

// mostOf is the number of the command that made most files, or 0.
func mostOf(made map[int]int) (most int) {
	for id, n := range made {
		if id > 0 && (n > made[most] || n == made[most] && id > most || most == 0) {
			most = id
		}
	}
	return most
}
