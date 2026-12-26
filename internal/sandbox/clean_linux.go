package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// This file keeps the settings of git out of the box. They can hold a token.
// The cleaned copies lie in the layer's folder "clean", which is mounted above
// the project and below what commands write: a command can still change its
// view of them. Only a layer that runs nothing but git sees the real files.

// cleanFile is what cleanGit did with one version of a file.
type cleanFile struct {
	fp fingerprint
	// copied says that the box sees a cleaned copy.
	copied bool
}

func (l *layer) cleanPath(rel string) string { return filepath.Join(l.dir, "clean", rel) }

// cleanAt reports a file of the project whose cleaned copy the box sees.
func (l *layer) cleanAt(rel string) (cleanFile, bool) {
	c := l.cleaned[rel]
	return c, c.copied
}

// withClean puts the cleaned copies below rel above the project's folder.
func (l *layer) withClean(rel, project string) []string {
	clean := l.cleanPath(rel)
	if fi, err := os.Lstat(clean); l.git != nil || len(l.cleaned) == 0 || err != nil || !fi.IsDir() {
		return []string{project}
	}
	return []string{clean, project}
}

// gitFolders finds the git folders of the project that lie in no other one,
// once for each turn.
func (l *layer) gitFolders() []string {
	if !l.gitFound {
		l.gitTops, l.gitFound = findGitFolders(l.turn.Project), true
	}
	return l.gitTops
}

func findGitFolders(root string) (tops []string) {
	var mu sync.Mutex
	var wait sync.WaitGroup
	room := make(chan struct{}, 8)
	var walk func(dir string)
	walk = func(dir string) {
		list := entries(filepath.Join(root, dir))
		name := filepath.Base(dir)
		if safety.IsGitFolder(name, holds(list)) {
			mu.Lock()
			tops = append(tops, dir)
			mu.Unlock()
			return
		}
		for _, d := range list {
			if !d.IsDir() {
				continue
			}
			sub := filepath.Join(dir, d.Name())
			select {
			case room <- struct{}{}:
				wait.Add(1)
				go func() {
					defer func() { <-room; wait.Done() }()
					walk(sub)
				}()
			default:
				walk(sub)
			}
		}
	}
	walk(".")
	wait.Wait()
	slices.Sort(tops)
	return tops
}

// entries lists a folder. What this user cannot open, a command cannot either.
func entries(dir string) []os.DirEntry {
	f, err := os.Open(dir)
	if err != nil {
		return nil
	}
	defer f.Close()
	list, _ := f.ReadDir(-1)
	return list
}

func holds(list []os.DirEntry) func(string) bool {
	return func(name string) bool {
		return slices.ContainsFunc(list, func(d os.DirEntry) bool { return d.Name() == name })
	}
}

// cleanGit brings the cleaned copies up to date before a command.
func (l *layer) cleanGit() error {
	if l.git != nil {
		return nil
	}
	seen := map[string]bool{}
	var walk func(dir, git string) error
	walk = func(dir, git string) error {
		list := entries(filepath.Join(l.turn.Project, dir))
		if safety.IsGitFolder(filepath.Base(dir), holds(list)) {
			git = dir
		}
		for _, d := range list {
			rel := filepath.Join(dir, d.Name())
			in, err := filepath.Rel(git, rel)
			if err != nil {
				return err
			}
			switch {
			case d.IsDir() && in == "objects":
				err = walk(filepath.Join(rel, "info"), git)
			case d.IsDir() && safety.GitFileKind(in+"/x") != safety.GitPlain:
				err = walk(rel, git)
			case d.Type().IsRegular() && safety.GitFileKind(in) != safety.GitPlain:
				seen[rel] = true
				err = l.cleanOne(rel, safety.GitFileKind(in))
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
	for _, top := range l.gitFolders() {
		if err := walk(top, top); err != nil {
			return err
		}
	}
	for rel, c := range l.cleaned {
		if !seen[rel] {
			if c.copied {
				if err := l.dropClean(rel); err != nil {
					return err
				}
			}
			delete(l.cleaned, rel)
		}
	}
	return nil
}

// cleanOne looks at one file of git, unless it did so before.
func (l *layer) cleanOne(rel string, kind safety.GitFile) error {
	if old, ok := l.cleaned[rel]; ok && old.fp == l.fingerprintOf(rel) {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(l.turn.Project, rel), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
		return nil // the box does not see its text either
	}
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(f, safety.MaxGitText+1))
	if err != nil {
		return err
	}
	view, changed := safety.CleanGitFile(kind, data)
	if old := l.cleaned[rel]; old.copied {
		if err := l.dropClean(rel); err != nil {
			return err
		}
	}
	if changed {
		if err := l.cleanFolders(filepath.Dir(rel)); err != nil {
			return err
		}
		if err := os.WriteFile(l.cleanPath(rel), view, 0o600); err != nil {
			return err
		}
		if err := errors.Join(os.Chtimes(l.cleanPath(rel), fi.ModTime(), fi.ModTime()), os.Chmod(l.cleanPath(rel), fi.Mode().Perm())); err != nil {
			return err
		}
	}
	if l.cleaned == nil {
		l.cleaned = map[string]cleanFile{}
	}
	l.cleaned[rel] = cleanFile{fp: fingerprintFrom(fi), copied: changed}
	return nil
}

// cleanFolders makes the folders of a cleaned copy with the modes that the
// project's have: the box sees those of the copy.
func (l *layer) cleanFolders(rel string) error {
	if rel == "." {
		return nil
	}
	if err := l.cleanFolders(filepath.Dir(rel)); err != nil {
		return err
	}
	fi, err := os.Stat(filepath.Join(l.turn.Project, rel))
	if err != nil {
		return err
	}
	if err := os.Mkdir(l.cleanPath(rel), 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return os.Chmod(l.cleanPath(rel), fi.Mode().Perm()|0o700)
}

// dropClean removes a copy and the folders that are empty then.
func (l *layer) dropClean(rel string) error {
	if err := os.Remove(l.cleanPath(rel)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for dir := filepath.Dir(rel); dir != "."; dir = filepath.Dir(dir) {
		if os.Remove(l.cleanPath(dir)) != nil {
			break
		}
	}
	return nil
}

// runRemoteGit runs git commands that need the remotes of the project, in a
// layer of their own. Nothing but git and what the user set for it runs there.
func (l *layer) runRemoteGit(ctx context.Context, c Command) (Outcome, error) {
	if !safety.RemoteGit(c.Git) {
		return Outcome{}, errors.New("sandbox: this git command does not get the settings of the project")
	}
	git := systemTool("git")
	if git == "" {
		return Outcome{}, needsHost("git is not installed in a system folder")
	}
	line, err := gitLine(git, c.Git, safety.RemoteVerbs...)
	if err != nil {
		return Outcome{}, err
	}
	if err := privateWord(c.Dir, c.Git); err != nil {
		return Outcome{}, err
	}
	l.git = &gitBox{online: true, anywhere: slices.ContainsFunc(c.Git, func(args []string) bool { return args[0] == "submodule" })}
	if fi, err := os.Stat(l.turn.GitIgnore); err == nil && fi.Mode().IsRegular() {
		l.git.ignore = l.turn.GitIgnore
	}
	// A fetch runs no hook and no filter, so nothing there can be lost.
	fetches := func(args []string) bool { return args[0] == "fetch" || args[0] == "ls-remote" }
	if slices.ContainsFunc(c.Git, func(args []string) bool { return !fetches(args) }) {
		if _, err := l.preflight(ctx); err != nil {
			return Outcome{}, err
		}
	}
	clean := &addressCleaner{out: c.Out}
	c.Line, c.Out = line, clean
	out, err := l.Run(ctx, c)
	clean.flush()
	if cleanErr := l.cleanStaged(); cleanErr != nil {
		l.gone = true
		return out, fmt.Errorf("%w: the settings of git could not be cleaned: %v", ErrLayerGone, cleanErr)
	}
	return out, err
}

// cleanStaged cleans what git wrote with the real settings in view: later
// commands of the turn see it.
func (l *layer) cleanStaged() error {
	up := filepath.Join(l.dir, "up")
	isFolder := func(dir string) bool {
		return safety.IsGitFolder(filepath.Base(dir), func(name string) bool {
			_, err := os.Lstat(filepath.Join(up, dir, name))
			if err != nil {
				_, err = os.Lstat(filepath.Join(l.turn.Project, dir, name))
			}
			return err == nil
		})
	}
	for _, top := range l.gitTops {
		if _, err := os.Lstat(filepath.Join(up, top)); errors.Is(err, os.ErrNotExist) {
			continue
		}
		err := filepath.WalkDir(filepath.Join(up, top), func(p string, d os.DirEntry, err error) error {
			if d != nil && d.IsDir() && err == nil {
				return accessible(p)
			}
			if err != nil || !d.Type().IsRegular() {
				return err
			}
			rel, err := filepath.Rel(up, p)
			if err != nil {
				return err
			}
			_, in, ok := safety.GitPart(rel, isFolder)
			if !ok || safety.GitFileKind(in) == safety.GitPlain {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			view, changed := safety.CleanGitFile(safety.GitFileKind(in), data)
			if !changed {
				return nil
			}
			if err := os.Remove(p); err != nil {
				return err
			}
			return os.WriteFile(p, view, fi.Mode().Perm())
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// privateWord refuses a git command that names a file with the settings: git
// could copy its text into a commit or an error, as "git commit -F" does.
func privateWord(dir string, commands [][]string) error {
	for _, args := range commands {
		for _, w := range args[min(1, len(args)):] {
			tries := []string{w}
			if _, after, ok := strings.Cut(w, "="); ok {
				tries = append(tries, after)
			}
			if len(w) > 2 && w[0] == '-' && w[1] != '-' {
				for i := 2; i < min(len(w), 16); i++ {
					tries = append(tries, w[i:]) // -aFfile
				}
			}
			for _, p := range tries {
				if len(p) >= 4096 || strings.ContainsRune(p, 0) {
					continue
				}
				if !filepath.IsAbs(p) {
					p = filepath.Join(dir, p)
				}
				if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && safety.GitFileAt(p) != safety.GitPlain {
					return errors.New("sandbox: a git command may not use a file of the git folder itself, which can hold a password")
				}
			}
		}
	}
	return nil
}

// addressCleaner takes the passwords out of the addresses that git prints. It
// passes whole lines on.
type addressCleaner struct {
	out  io.Writer
	mu   sync.Mutex
	line []byte
}

func (a *addressCleaner) Write(p []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.line = append(a.line, p...)
	end := bytes.LastIndexAny(a.line, "\r\n") + 1
	if end == 0 && len(a.line) < 64<<10 {
		return len(p), nil
	}
	if end == 0 {
		end = len(a.line)
	}
	text := safety.CleanAddresses(string(a.line[:end]))
	a.line = append(a.line[:0], a.line[end:]...)
	return len(p), a.pass(text)
}

func (a *addressCleaner) pass(text string) error {
	if a.out == nil || text == "" {
		return nil
	}
	_, err := io.WriteString(a.out, text)
	return err
}

func (a *addressCleaner) flush() {
	a.mu.Lock()
	defer a.mu.Unlock()
	_ = a.pass(safety.CleanAddresses(string(a.line)))
	a.line = nil
}
