package repo

import (
	"bufio"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// sourceExts are the endings of files with code. Data, texts and settings are
// not code, and neither are lock files and pictures.
var sourceExts = func() map[string]bool {
	out := map[string]bool{}
	for _, ext := range strings.Fields(`
		.go .js .mjs .cjs .jsx .ts .mts .cts .tsx .vue .svelte .astro .html .htm .css .scss .sass .less
		.py .pyi .rb .php .pl .pm .lua .r .jl .sh .bash .zsh .fish .ps1 .sql .graphql .proto
		.java .kt .kts .scala .groovy .gradle .clj .cljs .cs .fs .vb .swift .m .mm .dart
		.c .h .cc .cpp .cxx .hh .hpp .hxx .rs .zig .nim .d .asm .s .cu .glsl
		.ex .exs .erl .hrl .hs .ml .mli .elm .lisp .el .scm .sol .tf .nix`) {
		out[ext] = true
	}
	return out
}()

func isSource(rel string) bool {
	name := strings.ToLower(filepath.Base(rel))
	return sourceExts[filepath.Ext(name)] && !strings.Contains(name, ".min.")
}

// BigCode reports whether the source files of the project hold more than limit
// bytes: the files that git tracks, or without git those in the folder. Folders
// of packages and build output do not count. It stops at the limit, looks only
// at sizes, and follows no link. An error leaves the question open.
func BigCode(ctx context.Context, root string, limit int64) (bool, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return false, err
	}
	defer dir.Close()
	c := &codeCount{dir: dir, left: limit}
	if _, err := os.Lstat(filepath.Join(root, ".git")); err == nil {
		if err := c.git(ctx, root); err == nil || ctx.Err() != nil {
			return c.left < 0, ctx.Err()
		}
		c.left = limit // git cannot answer
	}
	err = c.walk(ctx, root)
	return c.left < 0, err
}

type codeCount struct {
	dir  *os.Root
	left int64
}

// add counts one file and reports whether the limit is passed.
func (c *codeCount) add(rel string) bool {
	if isSource(rel) {
		if info, err := c.dir.Lstat(filepath.FromSlash(rel)); err == nil && info.Mode().IsRegular() {
			c.left -= info.Size()
		}
	}
	return c.left < 0
}

func (c *codeCount) git(ctx context.Context, root string) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := listTracked(ctx, root)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	last := ""
	for r := bufio.NewReader(out); ; {
		rel, err := r.ReadString(0)
		if err != nil {
			return cmd.Wait()
		}
		rel = strings.TrimSuffix(rel, "\x00")
		// A file with a merge conflict is listed several times.
		if rel == last || inSkipDir(rel) {
			continue
		}
		last = rel
		if c.add(rel) {
			stop()
			_ = cmd.Wait()
			return nil
		}
	}
}

func inSkipDir(rel string) bool {
	for {
		dir, rest, ok := strings.Cut(rel, "/")
		if !ok {
			return false
		}
		if _, skip := skipDirs[dir]; skip {
			return true
		}
		rel = rest
	}
}

// walk looks at maxFiles entries at most, so a home folder does not hold up the
// turn.
func (c *codeCount) walk(ctx context.Context, root string) error {
	seen := 0
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil // a folder that the user may not read
		}
		if d.IsDir() {
			if _, skip := skipDirs[d.Name()]; skip && path != root {
				return fs.SkipDir
			}
		}
		if seen++; seen > maxFiles {
			return fs.SkipAll
		}
		if rel, err := filepath.Rel(root, path); err == nil && d.Type().IsRegular() && c.add(rel) {
			return fs.SkipAll
		}
		return nil
	})
}
