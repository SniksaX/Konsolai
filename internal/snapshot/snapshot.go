// Package snapshot finds out which project files a command changed that ran
// outside the sandbox. It reads the files before the command and compares them
// after it, so that the changes can be recorded like those of a file tool.
package snapshot

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// The limits are variables for the tests.
var (
	// maxFiles is the most files a project may have.
	maxFiles = 50000
	// maxBefore is the largest file whose old text is kept: the history takes no
	// larger one. maxAfter is the same for the new text.
	maxBefore, maxAfter int64 = 1 << 20, 16 << 20
	// maxTotal bounds all old texts, and all new ones.
	maxTotal int64 = 64 << 20
	// maxChanges is the most files that one command may change.
	maxChanges = 500
	// readFor bounds the time to read the files before the command. A normal
	// project needs a small part of it.
	readFor = 400 * time.Millisecond
	// listFor bounds the time to list them.
	listFor = 3 * time.Second
)

// tick is more than the steps in which a file system counts time.
const tick = 20 * time.Millisecond

// State is the project before a command.
type State struct {
	root  string
	at    time.Time
	files map[string]*file
	left  map[string]bool
	err   error
}

type file struct {
	info os.FileInfo
	data []byte
	// read says that data is the whole text.
	read bool
}

// Changes is what a command changed.
type Changes struct {
	// List are the changes that can be recorded and undone. Deletions come first.
	List []sandbox.Change
	// Missed are the other changed files.
	Missed []string
	// Unknown says why nobody can tell what changed, or is "".
	Unknown string
}

// Take reads the files below root.
func Take(ctx context.Context, root string) *State {
	s := &State{root: root, at: time.Now(), files: map[string]*file{}, left: map[string]bool{}}
	names, left, err := list(ctx, root)
	if err != nil {
		s.err = err
		return s
	}
	for _, p := range left {
		s.left[strings.TrimSuffix(p, "/")] = true
	}
	found := make([]*file, len(names))
	parallel(len(names), func(i int) bool {
		if info, err := os.Lstat(filepath.Join(root, names[i])); err == nil && !info.IsDir() {
			found[i] = &file{info: info}
		}
		return true
	})
	var small []string
	for i, f := range found {
		if f == nil {
			continue
		}
		s.files[names[i]] = f
		if f.info.Mode().IsRegular() && f.info.Size() <= maxBefore {
			small = append(small, names[i])
		}
	}
	// The small files first: they are the most, and people wrote them.
	slices.SortFunc(small, func(a, b string) int { return int(s.files[a].info.Size() - s.files[b].info.Size()) })
	dir, err := os.OpenRoot(root)
	if err != nil {
		s.err = err
		return s
	}
	defer dir.Close()
	var total atomic.Int64
	parallel(len(small), func(i int) bool {
		f := s.files[small[i]]
		if time.Since(s.at) > readFor || ctx.Err() != nil || total.Add(f.info.Size()) > maxTotal {
			return false
		}
		if data, info, err := read(dir, small[i], maxBefore); err == nil {
			f.data, f.info, f.read = data, info, true
		}
		return true
	})
	return s
}

func list(ctx context.Context, root string) (files, left []string, err error) {
	ctx, cancel := context.WithTimeout(ctx, listFor)
	defer cancel()
	return repo.Watch(ctx, root, maxFiles)
}

// parallel calls do for 0 to n-1 until it returns false.
func parallel(n int, do func(i int) bool) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(8, runtime.GOMAXPROCS(0), n) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < n && do(i); i = int(next.Add(1)) - 1 {
			}
		})
	}
	wg.Wait()
}

var errNotRegular = errors.New("not a regular file")

// read returns the text of a regular file of at most limit bytes. It leaves the
// project through no link.
func read(root *os.Root, rel string, limit int64) ([]byte, os.FileInfo, error) {
	if info, err := root.Lstat(rel); err != nil || !info.Mode().IsRegular() {
		return nil, nil, errors.Join(errNotRegular, err)
	}
	f, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, nil, errors.Join(errNotRegular, err)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errNotRegular
	}
	return data, info, err
}

// Compare looks at the project again.
func (s *State) Compare(ctx context.Context) Changes {
	var c Changes
	names, err := []string(nil), s.err
	if err == nil {
		names, _, err = list(ctx, s.root)
	}
	if err != nil {
		c.Unknown = "the project's files could not be listed"
		if errors.Is(err, repo.ErrTooMany) {
			c.Unknown = "the project has too many files to look for changes"
		}
		return c
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		c.Unknown = "the project cannot be read"
		return c
	}
	defer root.Close()
	// A file that git ignores since then is not in the new list, but it is there.
	for p := range s.files {
		names = append(names, p)
	}
	slices.Sort(names)
	names = slices.Compact(names)
	// Nearly all files are as they were, and this finds them fast.
	differs := make([]bool, len(names))
	parallel(len(names), func(i int) bool {
		now, err := os.Lstat(filepath.Join(s.root, names[i]))
		was := s.files[names[i]]
		differs[i] = err != nil || was == nil || !s.untouched(was, now)
		return true
	})
	var total int64
	for i, p := range names {
		if !differs[i] {
			continue
		}
		if err := ctx.Err(); err != nil {
			c.Unknown = "the look for changes was stopped"
			return c
		}
		ch, changed, ok := s.compare(root, p)
		if !changed {
			continue
		}
		size := int64(len(ch.Before) + len(ch.After))
		if !ok || total+size > 2*maxTotal || sandbox.VisibleName(p) != p || !utf8.ValidString(p) {
			c.Missed = append(c.Missed, p)
			continue
		}
		total += size
		c.List = append(c.List, ch)
	}
	if len(c.List) > maxChanges {
		// Half of a branch switch is worse than none.
		for _, ch := range c.List {
			c.Missed = append(c.Missed, ch.Path)
		}
		slices.Sort(c.Missed)
		c.List = nil
	}
	// An undo goes backwards: it removes a new file before the old one comes
	// back in its place.
	slices.SortStableFunc(c.List, func(a, b sandbox.Change) int { return order(a) - order(b) })
	return c
}

func order(c sandbox.Change) int {
	if c.Deleted {
		return 0
	}
	return 1
}

// compare looks at one path. ok is false when its change cannot be recorded.
func (s *State) compare(root *os.Root, rel string) (c sandbox.Change, changed, ok bool) {
	c = sandbox.Change{Path: rel}
	was := s.files[rel]
	now, err := root.Lstat(rel)
	gone := errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || err == nil && now.IsDir()
	switch {
	case err != nil && !gone:
		return c, was != nil, false
	case gone && was == nil:
		return c, false, false
	case gone:
		c.Existed, c.Deleted, c.Before = true, true, was.data
		if !was.read {
			return c, true, false
		}
		sandbox.Describe(&c, was.info.Mode().Perm(), 0)
		return c, true, true
	case was == nil && s.older(now):
		return c, false, false // it was there, and only the list is new
	case was == nil && s.leftOut(rel):
		return c, true, false // nobody knows what it was before
	case was != nil && s.untouched(was, now):
		return c, false, false
	}
	differs := was == nil || !same(was.info, now)
	if !now.Mode().IsRegular() || was != nil && !was.info.Mode().IsRegular() || !differs && !was.read {
		return c, differs, false
	}
	data, info, err := read(root, rel, maxAfter)
	if err != nil {
		return c, differs, false
	}
	c.After = data
	if was == nil {
		sandbox.Describe(&c, 0, info.Mode().Perm())
		return c, true, true
	}
	c.Existed, c.Before = true, was.data
	runs := was.info.Mode()&0o111 != info.Mode()&0o111
	if was.read && bytes.Equal(was.data, data) && !runs {
		return c, false, false
	}
	oldMode := info.Mode().Perm()
	if runs {
		oldMode = was.info.Mode().Perm()
	}
	sandbox.Describe(&c, oldMode, info.Mode().Perm())
	return c, true, was.read
}

// leftOut reports a path that the first list left out, or that lies in a folder
// that it left out.
func (s *State) leftOut(rel string) bool {
	for ; rel != "."; rel = path.Dir(rel) {
		if s.left[rel] {
			return true
		}
	}
	return false
}

// older says that the file did not change since the state was taken.
func (s *State) older(fi os.FileInfo) bool {
	t := changeTime(fi)
	return !t.IsZero() && t.Before(s.at.Add(-tick))
}

func (s *State) untouched(was *file, now os.FileInfo) bool {
	return same(was.info, now) && s.older(now)
}

func same(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.Mode() == b.Mode() && a.ModTime().Equal(b.ModTime()) && changeTime(a).Equal(changeTime(b))
}
