package sandbox

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// This file holds the rules for a link in node_modules that points to another
// package there, such as node_modules/.bin/tool -> ../tool/cli. It is kept only
// when that package is in the project afterwards, and it is written last.

const packagesDir = "node_modules"

// packageOf splits the path of something in node_modules. top is the first
// node_modules of the path, pkg the folder of the package: below the last one.
func packageOf(rel string) (top, pkg string) {
	parts := strings.Split(rel, "/")
	last := -1
	for i, p := range parts {
		if p != packagesDir {
			continue
		}
		if last = i; top == "" {
			top = strings.Join(parts[:i+1], "/")
		}
	}
	end := last + 2
	if last >= 0 && end <= len(parts) && strings.HasPrefix(parts[end-1], "@") {
		end++ // @scope/name
	}
	if last < 0 || end > len(parts) {
		return "", ""
	}
	return top, strings.Join(parts[:end], "/")
}

// otherPackage reports a link in node_modules whose text names a place in
// another package of the same node_modules, and returns that place.
func otherPackage(rel, target string) (to string, ok bool) {
	if target == "" || path.IsAbs(target) || hidesText(target) || upAfterName(target) {
		return "", false
	}
	to = path.Join(path.Dir(rel), target)
	if !filepath.IsLocal(to) || hasGitPart(to) {
		return "", false
	}
	top, from := packageOf(rel)
	toTop, pkg := packageOf(to)
	if top == "" || top != toTop || from == pkg || strings.HasPrefix(path.Base(pkg), ".") {
		return "", false
	}
	return to, true
}

// future is the project as it will be with the chosen files and folders. With
// none of them it is the project as it is now.
type future struct {
	l       *layer
	files   map[string]bool
	above   map[string]bool // the folders that files need
	folders []string
	leave   *leaving
}

func (l *layer) future(files, folders []string, leave *leaving) *future {
	f := &future{l: l, files: map[string]bool{}, above: map[string]bool{}, folders: folders, leave: leave}
	for _, rel := range files {
		f.files[rel] = true
		if kind, _, err := l.look(rel); err != nil || kind != upFile && kind != upLink {
			continue
		}
		for d := path.Dir(rel); d != "." && !f.above[d]; d = path.Dir(d) {
			f.above[d] = true
		}
	}
	return f
}

// spot is what will be at one path. link is the target of a link, and other
// says that it is one of a new folder to another package.
type spot struct {
	exists, dir, other bool
	link               string
}

func spotOn(p string) spot {
	fi, err := os.Lstat(p)
	if err != nil {
		return spot{}
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		link, err := os.Readlink(p)
		return spot{exists: err == nil, link: link}
	}
	return spot{exists: true, dir: fi.IsDir()}
}

// at looks at rel itself: the caller has looked at the folders above it.
func (f *future) at(rel string) spot {
	up := filepath.Join(f.l.dir, "up", rel)
	for _, d := range f.folders {
		if rel == d {
			return spotOn(up)
		}
		if !strings.HasPrefix(rel, d+"/") {
			continue
		}
		fi, err := os.Lstat(up)
		if err != nil || isDeletedMark(fi) || f.leave.out(rel, fi.IsDir()) {
			return spot{}
		}
		target, why, other, err := folderPart(d, up, rel[len(d)+1:], fi)
		return spot{exists: err == nil && why == "", dir: fi.IsDir(), other: other, link: target}
	}
	if f.files[rel] {
		switch kind, _, err := f.l.look(rel); {
		case err != nil || kind == upGone:
			return spot{}
		case kind != upNone:
			return spotOn(up)
		}
	}
	if f.above[rel] {
		return spot{exists: true, dir: true}
	}
	return spotOn(filepath.Join(f.l.turn.Project, rel))
}

// missing says why a link of a new folder to another package is left out, or
// is "". Every part of its way must be a real folder or file.
func (f *future) missing(rel, target string) string {
	to, ok := otherPackage(rel, target)
	if !ok {
		return "the link leaves the folder: " + target
	}
	parts := strings.Split(to, "/")
	for i := range parts {
		p := strings.Join(parts[:i+1], "/")
		switch at := f.at(p); {
		case !at.exists:
			return f.nothing(to)
		case at.link != "":
			return "it goes through another link: " + p
		case !at.dir && (i < len(parts)-1 || wantsFolder(target)):
			return f.nothing(to)
		}
	}
	return ""
}

// dangles is missing for a link that is a change of its own. It may go through
// other links: badLink keeps its way in the project.
func (f *future) dangles(rel, target string) string {
	to, _ := otherPackage(rel, target)
	todo := strings.Split(to, "/")
	at, isDir := "", true
	for links := 0; len(todo) > 0; {
		part := todo[0]
		todo = todo[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			if at == "" {
				return f.nothing(to)
			}
			if at = path.Dir(at); at == "." {
				at = ""
			}
			continue
		}
		p := path.Join(at, part)
		next := f.at(p)
		if !next.exists || !isDir || next.other && f.missing(p, next.link) != "" {
			return f.nothing(to)
		}
		link := next.link
		if link == "" {
			at, isDir = p, next.dir
			continue
		}
		if links++; links > 40 {
			return f.nothing(to)
		}
		if path.IsAbs(link) {
			inside, err := filepath.Rel(f.l.turn.Project, link)
			if err != nil || !filepath.IsLocal(inside) {
				return f.nothing(to)
			}
			at, link = "", inside
		}
		todo = append(strings.Split(link, "/"), todo...)
	}
	if !isDir && wantsFolder(target) {
		return f.nothing(to)
	}
	return ""
}

func (f *future) nothing(to string) string {
	if fi, err := os.Lstat(filepath.Join(f.l.dir, "up", to)); err == nil && !isDeletedMark(fi) {
		return "its target is not kept: " + to
	}
	return "its target does not exist: " + to
}

// wantsFolder reports a target like "x/", which a file does not satisfy.
func wantsFolder(target string) bool {
	return strings.HasSuffix(target, "/") || strings.HasSuffix(target, "/.")
}

// PackageLinks implements Layer.
func (l *layer) PackageLinks(ctx context.Context, files, folders, without []string) (kept []string, left []Refusal, err error) {
	if err := l.mu.lock(ctx); err != nil {
		return nil, nil, err
	}
	defer l.mu.Unlock()
	if l.gone {
		return nil, nil, ErrLayerGone
	}
	now, err := l.changed(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	leave := l.sortPackages(ctx, now).without(without)
	f := l.future(files, folders, leave)
	add := func(rel, why string) {
		if why == "" {
			kept = append(kept, rel)
		} else {
			left = append(left, Refusal{rel, why})
		}
	}
	for _, dir := range folders {
		e := Entry{Path: dir}
		if err := l.lookIn(ctx, &e, leave); err != nil {
			return nil, nil, err
		}
		for _, it := range e.links {
			rel := path.Join(dir, it.path)
			add(rel, f.missing(rel, it.link))
		}
	}
	for _, rel := range files {
		target, err := os.Readlink(filepath.Join(l.dir, "up", rel))
		if err != nil {
			continue // not a link
		}
		if _, ok := otherPackage(rel, target); ok {
			add(rel, f.dangles(rel, target))
		}
	}
	return kept, left, nil
}

// writeLinks writes the chosen links of a folder that is in its place already.
// Each one is checked again against the real files.
func (l *layer) writeLinks(root *os.Root, c *folderCopy) (failed []Refusal) {
	now := l.future(nil, nil, nil)
	for _, it := range c.late {
		rel := path.Join(c.dir, it.path)
		err := checkParents(root, rel)
		if err == nil {
			if why := now.missing(rel, it.link); why != "" {
				err = errors.New(why)
			}
		}
		if err == nil {
			err = root.Symlink(it.link, rel)
		}
		if errors.Is(err, os.ErrExist) {
			err = errConflict
		}
		if err != nil {
			failed = append(failed, Refusal{rel, err.Error()})
		}
	}
	return failed
}
