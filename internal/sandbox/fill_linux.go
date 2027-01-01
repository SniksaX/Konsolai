package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"

	"golang.org/x/sys/unix"
)

// Fill implements Layer.
func (l *layer) Fill(ctx context.Context, files map[string]Put) error {
	if err := l.mu.lock(ctx); err != nil {
		return err
	}
	defer l.mu.Unlock()
	if l.gone {
		return ErrLayerGone
	}
	root, err := os.OpenRoot(l.turn.Project)
	if err != nil {
		return err
	}
	defer root.Close()
	paths := make([]string, 0, len(files))
	for rel, f := range files {
		if rel != path.Clean(rel) || rel == "." || !filepath.IsLocal(rel) || hasGitPart(rel) {
			return fmt.Errorf("sandbox: %s: %s", VisibleName(rel), reasonGit)
		}
		if len(f.Data) > maxFileBytes {
			return errTooLarge
		}
		paths = append(paths, rel)
	}
	// A new folder can stand where a file was deleted, so that comes first.
	sort.Slice(paths, func(i, j int) bool {
		if a, b := files[paths[i]].Gone, files[paths[j]].Gone; a != b {
			return a
		}
		return paths[i] < paths[j]
	})
	for _, rel := range paths {
		if err := l.fill(root, rel, files[rel]); err != nil {
			return fmt.Errorf("sandbox: %s: %w", VisibleName(rel), err)
		}
	}
	return nil
}

func (l *layer) fill(root *os.Root, rel string, f Put) error {
	base, known := l.base[rel]
	if !known {
		old, err := readProject(root, rel)
		// A folder or a link of the user stands there now: that is another version.
		if err != nil && !errors.Is(err, errIsLink) && !errors.Is(err, errIsFolder) && !errors.Is(err, errParentFile) {
			return err
		}
		if base = old.fp; err != nil || versionOf(old) != f.Was {
			base = unknown
		}
	}
	if f.Gone {
		if err := l.takeAway(rel); err != nil {
			return err
		}
	} else if err := l.put(rel, f.Data, f.Mode.Perm()); err != nil {
		return err
	}
	l.base[rel] = base
	delete(l.brought, rel)
	l.named[rel] = true
	return nil
}

// takeAway deletes a file in the layer as a command would.
func (l *layer) takeAway(rel string) error {
	if kind, _, err := l.look(rel); err != nil || kind == upGone {
		return err
	}
	if err := l.makeParents(rel); err != nil {
		return err
	}
	dst := filepath.Join(l.dir, "up", rel)
	if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	delete(l.mirror, rel)
	if _, err := os.Lstat(filepath.Join(l.turn.Project, rel)); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return unix.Mknod(dst, unix.S_IFCHR, 0)
}

// versionOf is Put.Was for the project's version.
func versionOf(f projectFile) string {
	if !f.fp.exists {
		return ""
	}
	return hashOf(f.data)
}
