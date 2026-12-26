// Package undo applies the recorded file changes the /undo command and the
// page's undo and regenerate-with-undo share: it compares each file with the
// record, and either removes what the answer created or atomically writes the recorded
// before content back. The command keeps its prompts, printing and exit codes;
// the page keeps its JSON errors.
package undo

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/store"
)

// State compares a file on disk with a recorded change.
type State int

const (
	// Applied: the file is as the change left it.
	Applied State = iota
	// Done: the file is as it was before the change. The change was undone, or
	// recorded and then not written.
	Done
	// Changed: something else changed the file since.
	Changed
)

// ChangedError says that a file or a folder was changed after the record.
type ChangedError struct {
	Path   string `json:"path"`
	Folder bool   `json:"folder"`
}

func (e *ChangedError) Error() string { return e.Path + ": changed since" }

// version is what matters of a file for a comparison.
type version struct {
	exists, link bool
	hash         string
	mode         fs.FileMode
}

// deleted reports whether the recorded change removed the file: it existed and
// has no after hash.
func deleted(r store.FileChangeRow) bool { return r.ExistedBefore && r.AfterHash == "" }

// newLink reports whether the change created a symbolic link. Its after hash
// is the hash of the target. The sandbox writes this first line itself.
func newLink(r store.FileChangeRow) bool { return strings.HasPrefix(r.Diff, "new link\n") }

// oldMode returns the mode of the file before a change of its execute bit. The
// sandbox writes that line first; no other tool's diff starts like this.
func oldMode(r store.FileChangeRow) (fs.FileMode, bool) {
	var mode uint32
	_, err := fmt.Sscanf(r.Diff, "old mode %o\n", &mode)
	return fs.FileMode(mode), err == nil && r.ExistedBefore
}

// deletedMode returns the mode of a deleted file, which the sandbox writes first
// when it is not the common one.
func deletedMode(r store.FileChangeRow) fs.FileMode {
	var mode uint32
	if _, err := fmt.Sscanf(r.Diff, "deleted file mode %o\n", &mode); err != nil {
		return 0o644
	}
	return fs.FileMode(mode).Perm()
}

// place is where a change's file is. The path of a file outside the project is
// absolute.
func place(base string, r store.FileChangeRow) string {
	if filepath.IsAbs(r.Path) {
		return filepath.Clean(r.Path)
	}
	return filepath.Join(base, r.Path)
}

// emptyFolders reports a folder that holds nothing but folders, apart from the
// files in gone. A command may have made one in the place of a deleted file.
func emptyFolders(base, path string, gone map[string]version) bool {
	err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if rel, err := filepath.Rel(base, p); err == nil {
			if v, ok := gone[rel]; ok && !v.exists {
				return nil
			}
		}
		return errNotEmpty
	})
	return err == nil
}

var errNotEmpty = errors.New("undo: not empty")

// removeFolders removes a folder that holds nothing but folders. It touches
// nothing when there is anything else in it.
func removeFolders(path string) error {
	var dirs []string
	if err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			err = errNotEmpty
		}
		dirs = append(dirs, p)
		return err
	}); err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Remove(dirs[i]); err != nil {
			return err
		}
	}
	return nil
}

// Folder reports whether the change is a new folder that was kept as a whole,
// and the number of files it had.
func Folder(r store.FileChangeRow) (files int, ok bool) { return sandbox.FolderFiles(r.AfterHash) }

// FolderNow counts the files a kept folder has today.
func FolderNow(base string, r store.FileChangeRow) (int, error) {
	mark, err := sandbox.MarkFolder(place(base, r))
	if err != nil {
		return 0, err
	}
	files, _ := sandbox.FolderFiles(mark)
	return files, nil
}

// Current reads the file one recorded change points at, under base. A file the
// change deleted, and that is still gone, reads as nil.
func Current(base string, r store.FileChangeRow) ([]byte, error) {
	path := place(base, r)
	if newLink(r) {
		if target, err := os.Readlink(path); err == nil {
			return []byte(target), nil
		}
	}
	b, err := os.ReadFile(path)
	if deleted(r) && errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return b, err
}

// Hash is the content hash the store records as a file change's after hash.
func Hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Check reads the file of one change and compares it with the record. A
// missing file that should be there is an error.
func Check(base string, r store.FileChangeRow) (State, error) {
	v, err := look(base, r, nil)
	if err != nil {
		return Changed, err
	}
	s := v.compare(r)
	if s == Changed && !v.exists {
		_, err = os.Lstat(place(base, r))
	}
	return s, err
}

// look reads the present version of a change's file. gone holds the files that
// newer changes of the list will remove.
func look(base string, r store.FileChangeRow, gone map[string]version) (version, error) {
	path := place(base, r)
	if _, ok := Folder(r); ok {
		if _, err := folderPath(r); err != nil {
			return version{}, err
		}
	}
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) { // a file can be in the place of its folder
		return version{}, nil
	}
	if err != nil {
		return version{}, err
	}
	if fi.IsDir() && deleted(r) && emptyFolders(base, path, gone) {
		return version{}, nil
	}
	v := version{exists: true, mode: fi.Mode()}
	if _, ok := Folder(r); ok {
		if fi.IsDir() {
			v.hash, err = sandbox.MarkFolder(path)
		}
		return v, err
	}
	v.link = newLink(r) && fi.Mode()&fs.ModeSymlink != 0
	b, err := Current(base, r)
	v.hash = Hash(b)
	if st, statErr := os.Stat(path); statErr == nil {
		v.mode = st.Mode()
	}
	return v, err
}

func (v version) compare(r store.FileChangeRow) State {
	mode, changedMode := oldMode(r)
	switch {
	case !v.exists && !r.ExistedBefore:
		return Done
	case v.exists && !v.link && r.ExistedBefore && r.BeforeHash != "" && v.hash == r.BeforeHash &&
		(!changedMode || (v.mode^mode)&0o111 == 0):
		return Done
	case !v.exists && deleted(r):
		return Applied
	case v.exists && !deleted(r) && v.hash == r.AfterHash && v.link == newLink(r):
		return Applied
	}
	return Changed
}

// before is the version that is there once the change is undone.
func (v version) before(r store.FileChangeRow) version {
	if mode, ok := oldMode(r); ok {
		v.mode = mode
	}
	return version{exists: r.ExistedBefore, hash: r.BeforeHash, mode: v.mode}
}

// Plan checks every change of a list, newest first, without writing anything.
// It returns those still to undo. An error is about the first one that
// cannot be undone; a *ChangedError says the user changed it.
func Plan(base string, rows []store.FileChangeRow) ([]store.FileChangeRow, error) {
	// An older change of a file matches only after the newer one is undone.
	then := map[string]version{}
	var todo []store.FileChangeRow
	for _, r := range rows {
		path := filepath.Clean(r.Path)
		v, seen := then[path]
		if !seen {
			var err error
			if v, err = look(base, r, then); err != nil {
				return nil, fmt.Errorf("%s: %w", r.Path, err)
			}
		}
		switch s := v.compare(r); {
		case s == Done:
			continue
		case r.UndoBlocked != "":
			return nil, fmt.Errorf("%s: cannot be undone: %s", r.Path, r.UndoBlocked)
		case s == Changed:
			_, folder := Folder(r)
			return nil, &ChangedError{Path: r.Path, Folder: folder}
		}
		then[path] = v.before(r)
		todo = append(todo, r)
	}
	return todo, nil
}

// Undo takes one change back, whatever the file is now.
func Undo(base string, r store.FileChangeRow) error {
	if _, ok := Folder(r); ok {
		return removeFolder(base, r)
	}
	if r.ExistedBefore {
		return restore(base, r)
	}
	return os.Remove(place(base, r))
}

// folderPath is the path of a kept folder, which must be a real place in the
// project outside git's data.
func folderPath(r store.FileChangeRow) (string, error) {
	path := filepath.Clean(r.Path)
	ok := path != "." && filepath.IsLocal(path)
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		ok = ok && !strings.EqualFold(part, ".git")
	}
	if !ok {
		return "", fmt.Errorf("refused to remove the folder %q", r.Path)
	}
	return path, nil
}

// removeFolder deletes a folder. It leaves base through no link.
func removeFolder(base string, r store.FileChangeRow) error {
	path, err := folderPath(r)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer root.Close()
	fi, err := root.Lstat(path)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a folder", path)
	}
	return root.RemoveAll(path)
}

// restore atomically writes the recorded before content back, keeping the mode
// of an existing file except for an execute bit the change set or removed. A
// file that is gone comes back with its folder.
func restore(base string, r store.FileChangeRow) error {
	path := place(base, r)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if deleted(r) {
		if fi, err := os.Lstat(path); err == nil && fi.IsDir() {
			if err := removeFolders(path); err != nil {
				return err
			}
		}
	}
	f, err := os.CreateTemp(dir, ".konsolai-undo-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		_ = f.Close()
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(r.BeforeContent); err != nil {
		return err
	}
	mode := fs.FileMode(0o600)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	} else if deleted(r) {
		mode = deletedMode(r)
	}
	if old, ok := oldMode(r); ok {
		mode = mode&^0o111 | old&0o111
	}
	_ = f.Chmod(mode)
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
