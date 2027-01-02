package team

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/staging"
)

// What a worker puts into the scratch folder is for its own tries. It is never joined, but
// after a pause the worker finds it again: it lies in a line of its own.

// maxTries and maxTryBytes bound what is kept of them.
const (
	maxTries    = 300
	maxTryBytes = 16 << 20
)

// triesLine is the branch of the tries of one worker.
func triesLine(name string) string { return "tries/" + name }

// ownScratch says that the project has no folder of this name, so all in it are tries.
func (t *Team) ownScratch() bool {
	_, err := os.Lstat(filepath.Join(t.o.Project, safety.ScratchFolder))
	return errors.Is(err, fs.ErrNotExist)
}

// keepTries stores the tries of a worker. What does not fit or cannot be read is left out:
// nobody needs it for the result.
func (t *Team) keepTries(ctx context.Context, box *staging.Box, worker string, c sandbox.Changes) error {
	if !t.ownScratch() {
		return nil
	}
	var paths []string
	for _, w := range c.List {
		if safety.InScratch(w.Path) && goodPath(w.Path) && w.Kind != sandbox.Deleted && w.Kind != sandbox.Linked && w.Kind != sandbox.Special &&
			safety.DependencyFolder(w.Path+"/x") == "" && safety.ToolCache(w.Path+"/x") == "" && !safety.IsEnvFile(filepath.Base(w.Path)) {
			paths = append(paths, w.Path)
		}
	}
	line := triesLine(worker)
	head := t.repo.head(ctx, line)
	if head == "" && len(paths) == 0 {
		return nil
	}
	old, err := t.repo.files(ctx, head)
	if err != nil {
		return err
	}
	now, data, size := files{}, map[string][]byte{}, 0
	for _, rel := range paths {
		f, err := box.Read(ctx, rel)
		if ctx.Err() != nil || errors.Is(err, sandbox.ErrLayerGone) {
			return errors.Join(err, ctx.Err())
		}
		if err != nil || !f.Staged || f.Dir || !f.Exists || len(now) == maxTries || size+len(f.Data) > maxTryBytes {
			continue
		}
		h := blobHash(f.Data)
		size += len(f.Data)
		now[rel], data[h] = file{Hash: h, Exec: f.Mode&0o100 != 0}, f.Data
	}
	if sameFiles(old, now) {
		return nil
	}
	var parents []string
	if head != "" {
		parents = []string{head}
	}
	_, err = t.repo.commit(ctx, line, "tries of "+worker, parents, now, data)
	return err
}

// giveTries puts them into a new copy of the worker.
func (t *Team) giveTries(ctx context.Context, box *staging.Box, worker string) error {
	head := t.repo.head(ctx, triesLine(worker))
	if head == "" || !t.ownScratch() {
		return nil
	}
	tries, err := t.repo.files(ctx, head)
	if err != nil {
		return err
	}
	return t.fill(ctx, box, tries, nil)
}
