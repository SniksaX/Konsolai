package web

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestGitBranch(t *testing.T) {
	commit := strings.Repeat("0123456789", 4)
	for name, c := range map[string]struct {
		files  map[string]string // from the project's folder
		folder string
		branch string
		known  bool
	}{
		"no repository":    {files: map[string]string{"a": ""}, known: true},
		"branch":           {files: map[string]string{".git/HEAD": "ref: refs/heads/feat/new-page\n"}, branch: "feat/new-page", known: true},
		"folder below":     {files: map[string]string{".git/HEAD": "ref: refs/heads/main\n", "a/b/c": ""}, folder: "a/b", branch: "main", known: true},
		"detached":         {files: map[string]string{".git/HEAD": commit + "\n"}, branch: "0123456", known: true},
		"worktree":         {files: map[string]string{"w/.git": "gitdir: ../main/.git/worktrees/w\n", "main/.git/worktrees/w/HEAD": "ref: refs/heads/side\n"}, folder: "w", branch: "side", known: true},
		"no HEAD":          {files: map[string]string{".git/config": ""}},
		"no such folder":   {folder: "gone"},
		"another file":     {files: map[string]string{".git": "gitdir: other", "other/HEAD": "password of somebody\n"}},
		"no git file":      {files: map[string]string{".git": "text"}},
		"hidden character": {files: map[string]string{".git/HEAD": "ref: refs/heads/a\u202eb\n"}},
		"two lines":        {files: map[string]string{".git/HEAD": "ref: refs/heads/a\nb\n"}},
		"kept elsewhere":   {files: map[string]string{".git/HEAD": "ref: refs/heads/.invalid\n"}},
		"too long":         {files: map[string]string{".git/HEAD": "ref: refs/heads/" + strings.Repeat("a", maxGitFile)}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for file, text := range c.files {
				path := filepath.Join(dir, file)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if branch, known := gitBranch(filepath.Join(dir, c.folder)); branch != c.branch || known != c.known {
				t.Errorf("%q, known %v", branch, known)
			}
		})
	}
	// A pipe must not make the page wait.
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, ".git", "HEAD"), 0o644); err != nil {
		t.Skip(err)
	}
	if branch, known := gitBranch(dir); branch != "" || known {
		t.Errorf("a pipe: %q, known %v", branch, known)
	}
}
