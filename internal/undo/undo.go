// Package undo applies the recorded file changes the /undo command and the
// page's regenerate-with-undo share: it reads the current file, compares it
// with the recorded after hash, and either removes a file the answer created or
// atomically writes the recorded before content back. The command keeps its
// prompts, printing and exit codes; the page keeps its JSON errors.
package undo

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"github.com/SniksaX/Konsolai/internal/store"
)

// deleted reports whether the recorded change removed the file: it existed and
// has no after hash.
func deleted(r store.FileChangeRow) bool { return r.ExistedBefore && r.AfterHash == "" }

// Current reads the file one recorded change points at, under base. A file the
// change deleted, and that is still gone, reads as nil.
func Current(base string, r store.FileChangeRow) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(base, r.Path))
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

// Matches reports whether the current content is still the recorded after
// state, so reverting cannot clobber a file the user edited since.
func Matches(content []byte, r store.FileChangeRow) bool {
	if deleted(r) {
		return content == nil
	}
	return Hash(content) == r.AfterHash
}

// Remove deletes a file the recorded change created.
func Remove(base string, r store.FileChangeRow) error {
	return os.Remove(filepath.Join(base, r.Path))
}

// Restore atomically writes the recorded before content back, keeping the mode
// of an existing file. A deleted file comes back with its folder.
func Restore(base string, r store.FileChangeRow) error {
	path := filepath.Join(base, r.Path)
	dir := filepath.Dir(path)
	if deleted(r) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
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
	if fi, err := os.Stat(path); err == nil {
		_ = f.Chmod(fi.Mode().Perm())
	} else if deleted(r) {
		_ = f.Chmod(0o644)
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
