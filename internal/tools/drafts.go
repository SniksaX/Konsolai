package tools

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/staging"
)

// fileView is where the file tools read and write. In a try-first turn the
// project's files are the versions in the sandbox, as the commands see them;
// everything else, and every other turn, uses the disk.
type fileView struct {
	guard *safety.Guard
	box   *staging.Box
}

// CurrentPath returns where the version of a file that counts in this turn lies
// on disk. A file that a command deleted gives os.ErrNotExist.
func CurrentPath(guard *safety.Guard, box *staging.Box, abs string) (string, error) {
	return fileView{guard, box}.at(abs)
}

// draft returns the path below the project root when abs belongs to the sandbox.
func (v fileView) draft(abs string) (rel string, ok bool) {
	if v.box.Off() || !v.box.TryFirst || v.guard == nil {
		return "", false
	}
	rel, err := filepath.Rel(v.guard.Root(), abs)
	return rel, err == nil && filepath.IsLocal(rel) && rel != "."
}

func (v fileView) at(abs string) (string, error) {
	rel, ok := v.draft(abs)
	if !ok {
		return abs, nil
	}
	f, err := v.box.Read(context.Background(), rel)
	switch {
	case err != nil:
		return "", draftError(err)
	case !f.Staged || f.Dir:
		return abs, nil
	case !f.Exists:
		return "", &os.PathError{Op: "open", Path: abs, Err: syscall.ENOENT}
	}
	return f.Path, nil
}

func draftError(err error) error {
	if errors.Is(err, sandbox.ErrMoved) {
		return errors.New("the file changed since it was read; read it again")
	}
	return errors.New(strings.TrimPrefix(err.Error(), "sandbox: "))
}

// stat is os.Stat for the version that counts. A folder that only the sandbox
// has is found by what is in it.
func (v fileView) stat(abs string) (fi fs.FileInfo, at string, err error) {
	if at, err = v.at(abs); err != nil {
		return nil, "", err
	}
	fi, err = os.Stat(at)
	if err != nil {
		if list, listErr := v.readDir(abs); listErr == nil && len(list) > 0 {
			return folderInfo{name: filepath.Base(abs)}, abs, nil
		}
	}
	return fi, at, err
}

type folderInfo struct {
	fs.FileInfo
	name string
}

func (f folderInfo) Name() string      { return f.name }
func (f folderInfo) IsDir() bool       { return true }
func (f folderInfo) Mode() fs.FileMode { return fs.ModeDir | 0o755 }

// readDir lists a folder: names, a slash behind each folder.
func (v fileView) readDir(abs string) ([]string, error) {
	entries, err := os.ReadDir(abs)
	names := map[string]bool{} // name, and whether it is a folder
	for _, e := range entries {
		names[e.Name()] = e.IsDir()
	}
	rel, ok := v.draft(abs)
	if !v.box.Off() && v.box.TryFirst && v.guard != nil && abs == v.guard.Root() {
		rel, ok = "", true
	}
	if ok {
		// Packages that another sandbox lent are no changes of this one.
		if f, readErr := v.box.Read(context.Background(), cmp.Or(rel, ".")); readErr == nil && f.Dir && f.Path != "" {
			if f.Alone {
				clear(names)
			}
			lent, _ := os.ReadDir(f.Path)
			for _, e := range lent {
				if e.Type()&fs.ModeCharDevice != 0 {
					delete(names, e.Name())
				} else {
					names[e.Name()] = e.IsDir()
				}
			}
			err = nil
		}
		c, changesErr := v.box.Changes(context.Background())
		if changesErr != nil {
			return nil, draftError(changesErr)
		}
		prefix, found := "", false
		if rel != "" {
			prefix = rel + "/"
		}
		// Deleted entries come first: a new folder can take the place of a file.
		for _, w := range c.List {
			if w.Kind != sandbox.Deleted {
				continue
			}
			if name, below := strings.CutPrefix(w.Path, prefix); below && !strings.Contains(name, "/") {
				delete(names, name)
			} else if rel == w.Path || strings.HasPrefix(prefix, w.Path+"/") {
				names, err = map[string]bool{}, &os.PathError{Op: "open", Path: abs, Err: syscall.ENOENT}
			}
		}
		for _, w := range c.List {
			if name, below := strings.CutPrefix(w.Path, prefix); below && w.Kind != sandbox.Deleted {
				name, _, folder := strings.Cut(name, "/")
				names[name] = folder
				found = true
			}
		}
		if found {
			err = nil
		}
	}
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(names))
	for name, folder := range names {
		if folder {
			name += "/"
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

// files lists the project's files with what the sandbox adds and takes away.
// New files that the project ignores are left out, as list does for others.
func (v fileView) files(list FileLister, ignored func(ctx context.Context, root string, paths []string) (map[string]bool, error)) FileLister {
	if v.box.Off() || !v.box.TryFirst || v.guard == nil {
		return list
	}
	return func(ctx context.Context) ([]string, error) {
		files, err := list(ctx)
		if err != nil {
			return nil, err
		}
		c, err := v.box.Changes(ctx)
		if err != nil {
			return nil, draftError(err)
		}
		if len(c.List) == 0 {
			return files, nil
		}
		gone := map[string]bool{}
		var added []string
		for _, w := range c.List {
			switch w.Kind {
			case sandbox.Deleted:
				gone[w.Path] = true
			case sandbox.Added:
				added = append(added, w.Path)
			case sandbox.Linked, sandbox.Special:
				gone[w.Path] = true // the file tools do not read it
			}
		}
		skip, err := ignored(ctx, v.guard.Root(), added)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, f := range files {
			if !under(gone, f) {
				out = append(out, f)
			}
		}
		for _, f := range added {
			if !skip[f] {
				out = append(out, f)
			}
		}
		sort.Strings(out)
		return out, nil
	}
}

func under(set map[string]bool, rel string) bool {
	for p := rel; ; {
		if set[p] {
			return true
		}
		i := strings.LastIndexByte(p, '/')
		if i < 0 {
			return false
		}
		p = p[:i]
	}
}

// write saves a file. old is the text the caller edited, existed whether there
// was one. drafted says that it waits in the sandbox.
func (v fileView) write(ctx context.Context, abs, text, old string, existed bool) error {
	if rel, ok := v.draft(abs); ok {
		if err := v.box.Stage(ctx, rel, sandbox.File{Exists: existed, Data: []byte(old)}, []byte(text)); err != nil {
			return draftError(err)
		}
		return nil
	}
	if !existed {
		if err := os.MkdirAll(filepath.Dir(abs), 0755); err != nil {
			return err
		}
	}
	return atomicWrite(abs, text)
}

// change is what a file tool reports: a change of the project, or a draft.
func (v fileView) change(r Result, abs string, c *FileChange) Result {
	if rel, ok := v.draft(abs); ok {
		r.Draft = filepath.ToSlash(rel)
	} else {
		r.Change = c
	}
	return r
}
