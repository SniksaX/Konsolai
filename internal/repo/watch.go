package repo

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// ErrTooMany says that a folder has more files than Watch may list.
var ErrTooMany = errors.New("repo: too many files")

// Watch lists the files and links below root whose changes matter to the user:
// not .git, not what git ignores and no installed packages. left are the files
// and folders that it left out, a folder with a slash at the end. Without git the
// usual folders of tools are left out.
func Watch(ctx context.Context, root string, most int) (files, left []string, err error) {
	if _, err := os.Lstat(filepath.Join(Root(root), ".git")); err == nil {
		if files, left, err = watchGit(ctx, root, most); err == nil || errors.Is(err, ErrTooMany) || ctx.Err() != nil {
			return files, left, err
		}
	}
	return watchWalk(ctx, root, most)
}

func watchGit(ctx context.Context, root string, most int) (files, left []string, err error) {
	list := func(args ...string) *exec.Cmd {
		cmd := listTracked(ctx, root)
		// The last word is the "--" in front of the paths.
		cmd.Args = append(cmd.Args[:len(cmd.Args)-1], args...)
		return cmd
	}
	type result struct {
		out []byte
		err error
	}
	ignored := make(chan result, 1)
	go func() {
		out, err := list("-o", "-i", "--exclude-standard", "--directory").Output()
		ignored <- result{out, err}
	}()
	out, err := list("-c", "-o", "--exclude-standard").Output()
	skipped := <-ignored
	if err = errors.Join(err, skipped.err); err != nil {
		return nil, nil, err
	}
	left = splitZero(skipped.out)
	seen := map[string]bool{}
	for _, p := range splitZero(out) {
		switch dir := safety.DependencyFolder(p); {
		case seen[p]:
		case dir != "":
			if !seen[dir] {
				left = append(left, dir+"/")
			}
			seen[dir] = true
		case strings.HasSuffix(p, "/"): // another repository
			left = append(left, p)
		default:
			files = append(files, p)
		}
		seen[p] = true
	}
	if len(files) > most {
		return nil, nil, ErrTooMany
	}
	return files, left, nil
}

func splitZero(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
}

func watchWalk(ctx context.Context, root string, most int) (files, left []string, err error) {
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if p == root {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if _, skip := skipDirs[d.Name()]; skip || err != nil || safety.DependencyFolder(rel+"/x") != "" {
				left = append(left, rel+"/")
				return fs.SkipDir
			}
			return nil
		}
		if err != nil {
			return nil // it is gone or closed
		}
		if files = append(files, rel); len(files) > most {
			return ErrTooMany
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return files, left, nil
}
