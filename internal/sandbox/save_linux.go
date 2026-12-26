package sandbox

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"golang.org/x/sys/unix"
)

// maxSaved is the most a Save holds in memory.
const maxSaved = 64 << 20

type savedFile struct {
	data []byte
	mode os.FileMode
	link string
	gone bool
	// stamp is the staged version, so the next Save reads only what changed.
	stamp fingerprint
	base  fingerprint
	named bool
}

type saved struct {
	files map[string]savedFile
	// index knows the project's version of the files in a deleted folder.
	index *projectIndex
	left  []string
}

func (s *saved) Len() int       { return len(s.files) }
func (s *saved) Left() []string { return s.left }

// Save implements Layer.
func (l *layer) Save(ctx context.Context, last Saved) (Saved, error) {
	if err := l.mu.lock(ctx); err != nil {
		return nil, err
	}
	defer l.mu.Unlock()
	if l.gone {
		return nil, ErrLayerGone
	}
	c, err := l.changed(ctx, true)
	if err != nil {
		return nil, err
	}
	was, _ := last.(*saved)
	s := &saved{files: map[string]savedFile{}, index: l.index}
	// The files the model wrote come first: a build can leave very many others.
	list := slices.Clone(c.List)
	sort.SliceStable(list, func(i, j int) bool { return l.named[list[i].Path] && !l.named[list[j].Path] })
	room := maxSaved
	for _, w := range list {
		f := savedFile{base: l.was(w.Path), named: l.named[w.Path]}
		if w.Kind != Deleted {
			fi, err := os.Lstat(filepath.Join(l.dir, "up", w.Path))
			if err != nil {
				return nil, err
			}
			f.stamp = fingerprintFrom(fi)
		}
		switch w.Kind {
		case Deleted:
			f.gone = true
		case Linked:
			if f.link, err = os.Readlink(filepath.Join(l.dir, "up", w.Path)); err != nil {
				return nil, err
			}
		case Added, Changed:
			var old savedFile
			ok := false
			if was != nil {
				old, ok = was.files[w.Path]
			}
			switch {
			case ok && old.stamp == f.stamp:
				f.data, f.mode = old.data, old.mode
			case f.stamp.size > int64(room):
				s.left = append(s.left, w.Path)
				continue
			default:
				if f.data, f.mode, err = l.readUp(w.Path); err != nil {
					s.left = append(s.left, w.Path)
					continue
				}
			}
			if room -= len(f.data); room < 0 {
				s.left = append(s.left, w.Path)
				room = 0
				continue
			}
		default:
			s.left = append(s.left, w.Path)
			continue
		}
		s.files[w.Path] = f
	}
	return s, nil
}

// Restore implements Layer.
func (l *layer) Restore(ctx context.Context, from Saved) error {
	if err := l.mu.lock(ctx); err != nil {
		return err
	}
	defer l.mu.Unlock()
	if l.gone {
		return ErrLayerGone
	}
	s, ok := from.(*saved)
	if !ok {
		return nil
	}
	paths := make([]string, 0, len(s.files))
	for rel := range s.files {
		paths = append(paths, rel)
	}
	// A new folder can stand where a file was deleted, so that comes first.
	sort.Slice(paths, func(i, j int) bool {
		if a, b := s.files[paths[i]].gone, s.files[paths[j]].gone; a != b {
			return a
		}
		return paths[i] < paths[j]
	})
	l.index, l.restored = s.index, true
	for _, rel := range paths {
		f := s.files[rel]
		dst := filepath.Join(l.dir, "up", rel)
		var err error
		switch {
		case f.gone:
			if err = l.makeParents(rel); err == nil {
				err = unix.Mknod(dst, unix.S_IFCHR, 0)
			}
		case f.link != "":
			if err = l.makeParents(rel); err == nil {
				err = os.Symlink(f.link, dst)
			}
		default:
			err = l.put(rel, f.data, f.mode)
		}
		if err != nil {
			return fmt.Errorf("sandbox: %s: %w", VisibleName(rel), err)
		}
		if fi, err := os.Lstat(dst); err == nil {
			l.foreign[fingerprintFrom(fi).node()] = true
		}
		l.base[rel] = f.base
		if f.named {
			l.named[rel] = true
		}
	}
	return nil
}
