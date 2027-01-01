package team

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"github.com/SniksaX/Konsolai/internal/staging"
)

// The lead installs packages in its copy. The others get a copy of them, read-only
// and below their own: a folder in the run for each state of the packages. A round or
// a check that runs keeps the one it began with.

func (t *Team) packageDir(name string) string { return filepath.Join(t.o.Dir, "packages", name) }

// sharePackages copies the lead's packages when they changed.
func (t *Team) sharePackages(ctx context.Context, box *staging.Box) error {
	t.mu.Lock()
	last, name := t.packMark, strconv.Itoa(t.packN+1)
	t.mu.Unlock()
	mark, err := box.SharePackages(ctx, t.packageDir(name), last)
	if err != nil {
		return errors.Join(err, removeAll(t.packageDir(name)))
	}
	if mark == "" || mark == last {
		return nil // none, or the same
	}
	return t.change(func(s *State) {
		old := s.Packages
		t.packMark, t.packN, s.Packages = mark, t.packN+1, name
		t.dropPackages(old)
	})
}

// lend gives the packages for one round or check, or "". done ends the use.
func (t *Team) lend() (dir string, done func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	name := t.st.Packages
	if name == "" {
		return "", func() {}
	}
	t.packUse[name]++
	return t.packageDir(name), func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.packUse[name]--
		t.dropPackages(name)
	}
}

// dropPackages removes a copy that nobody uses and nobody will get. It runs with mu
// held.
func (t *Team) dropPackages(name string) {
	if name != "" && name != t.st.Packages && t.packUse[name] == 0 {
		_ = removeAll(t.packageDir(name))
	}
}

// openPackages takes over what an earlier process left.
func (t *Team) openPackages() {
	list, _ := os.ReadDir(filepath.Join(t.o.Dir, "packages"))
	there := false
	for _, d := range list {
		if n, err := strconv.Atoi(d.Name()); err == nil {
			t.packN = max(t.packN, n)
		}
		if there = there || d.Name() == t.st.Packages; d.Name() != t.st.Packages {
			_ = removeAll(t.packageDir(d.Name())) // also one that was not finished
		}
	}
	if !there {
		t.st.Packages = ""
	}
}

// removeAll is os.RemoveAll for a folder whose content can be without rights.
func removeAll(dir string) error {
	if os.RemoveAll(dir) == nil {
		return nil
	}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(dir)
}
