package tools

import (
	"os"
	"path/filepath"
	"sync"
)

// ScratchCwd is the run_shell cwd value that names the per-turn scratch
// directory. "./scratch" still names a project folder called scratch.
const ScratchCwd = "scratch"

// Scratch is one turn's scratch directory: created under the OS temp dir on
// first use, outside the project, open to run_shell only, and removed at the
// end of the turn.
type Scratch struct {
	mu  sync.Mutex
	dir string
}

// NewScratch returns a provider that creates nothing until Dir is called.
func NewScratch() *Scratch { return &Scratch{} }

// Dir creates the directory on first use and returns its resolved path.
func (s *Scratch) Dir() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir != "" {
		return s.dir, nil
	}
	dir, err := os.MkdirTemp("", "konsolai-scratch-*")
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	s.dir = dir
	return dir, nil
}

// Remove deletes the directory and everything in it; a later Dir creates a
// new one. Removing a scratch that was never used is a no-op.
func (s *Scratch) Remove() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		return nil
	}
	err := os.RemoveAll(s.dir)
	s.dir = ""
	return err
}
