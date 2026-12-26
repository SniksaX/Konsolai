package web

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/redact"
)

// maxGitFile bounds .git and HEAD. Each of them holds one line.
const maxGitFile = 4096

// gitBranch is the branch that is checked out in folder, or the short commit
// without one. An empty branch with known true means that folder is not in a git
// repository; known is false when that cannot be read. It starts no git process.
func gitBranch(folder string) (branch string, known bool) {
	if fi, err := os.Stat(folder); err != nil || !fi.IsDir() {
		return "", false
	}
	for dir := folder; ; dir = filepath.Dir(dir) {
		git := filepath.Join(dir, ".git")
		fi, err := os.Stat(git)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if filepath.Dir(dir) == dir {
				return "", true
			}
			continue
		case err != nil:
			return "", false
		case !fi.IsDir():
			// A worktree or a submodule: the file names the real folder.
			to, ok := strings.CutPrefix(gitLine(git), "gitdir: ")
			if !ok {
				return "", false
			}
			if git = to; !filepath.IsAbs(git) {
				git = filepath.Join(dir, git)
			}
		}
		branch = branchOf(gitLine(filepath.Join(git, "HEAD")))
		return branch, branch != ""
	}
}

// branchOf reads the line of a HEAD file. Anything but a branch or a commit
// gives "", because the project decides which file is read.
func branchOf(head string) string {
	if name, ok := strings.CutPrefix(head, "ref: refs/heads/"); ok {
		// ".invalid" stands there when git keeps the branch elsewhere.
		if strings.HasPrefix(name, ".") || strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsGraphic(r) }) {
			return ""
		}
		return redact.String(name)
	}
	if (len(head) != 40 && len(head) != 64) || strings.Trim(head, "0123456789abcdef") != "" {
		return ""
	}
	return head[:7]
}

// gitLine is the text of a small regular file, or "". It does not wait for a
// pipe.
func gitLine(path string) string {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	text, err := io.ReadAll(io.LimitReader(f, maxGitFile+1))
	if err != nil || len(text) > maxGitFile {
		return ""
	}
	return strings.TrimSpace(string(text))
}
