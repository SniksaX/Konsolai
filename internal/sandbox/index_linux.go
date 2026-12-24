package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
)

// projectIndex remembers every file of the project as the turn's first command
// found it. It tells the box's changes from the user's: what is staged started
// from the version in the index, so any other version in the project is newer.
//
// It is read while the command runs, to add no waiting time. A file that
// changes in that moment is marked as unknown, which counts as changed.
type projectIndex struct {
	done    chan struct{}
	stopped atomic.Bool
	files   map[string]fingerprint
}

// unknown equals no real version.
var unknown = fingerprint{exists: true, size: -1}

// clock is the time of the file system, comparable with a file's ctime.
func (l *layer) clock() (int64, error) {
	p := filepath.Join(l.dir, "etc", "clock")
	if err := os.WriteFile(p, []byte{'.'}, 0o600); err != nil {
		return 0, err
	}
	fi, err := os.Lstat(p)
	if err != nil {
		return 0, err
	}
	return fingerprintFrom(fi).ctim, nil
}

func (l *layer) startIndex() (*projectIndex, error) {
	start, err := l.clock()
	if err != nil {
		return nil, err
	}
	x := &projectIndex{done: make(chan struct{}), files: map[string]fingerprint{}}
	root := l.turn.Project
	go func() {
		defer close(x.done)
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if x.stopped.Load() {
				return filepath.SkipAll
			}
			if err != nil || p == root {
				return nil
			}
			rel := p[len(root)+1:]
			if d.IsDir() {
				if strings.HasSuffix(rel, ".git/objects") {
					return filepath.SkipDir
				}
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			fp := fingerprintFrom(fi)
			if fp.ctim > start {
				fp = unknown
			}
			x.files[rel] = fp
			return nil
		})
	}()
	return x, nil
}

// moved lists the files of the project that changed since the index was made. A
// nil index knows of none.
func (x *projectIndex) moved(ctx context.Context, root string) []string {
	if x == nil {
		return nil
	}
	<-x.done
	var out []string
	seen := map[string]bool{}
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err != nil || p == root {
			return nil
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if fi, err := d.Info(); err == nil && !d.IsDir() {
			rel := p[len(root)+1:]
			seen[rel] = true
			if was, ok := x.files[rel]; !ok || was != fingerprintFrom(fi) {
				out = append(out, rel)
			}
		}
		return nil
	})
	for rel := range x.files {
		if !seen[rel] && !hasGitPart(rel) && ctx.Err() == nil {
			out = append(out, rel)
		}
	}
	sort.Strings(out)
	return out
}

// stop ends the walk and waits for it. A nil index has none.
func (x *projectIndex) stop() {
	if x != nil {
		x.stopped.Store(true)
		<-x.done
	}
}

// was returns the project's version of a path that the layer's view is based
// on. The zero value says there was no such file.
func (l *layer) was(rel string) fingerprint {
	if fp, ok := l.base[rel]; ok {
		return fp
	}
	if l.index == nil {
		return fingerprint{}
	}
	<-l.index.done
	return l.index.files[rel]
}
