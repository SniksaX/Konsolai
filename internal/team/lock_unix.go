package team

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// lockRun keeps a second Konsolai out of a run. The lock ends with the process.
func lockRun(dir string) (*os.File, error) { return LockFile(filepath.Join(dir, "lock")) }

// LockFile takes a file for this process, or returns ErrInUse. Closing it gives it back.
func LockFile(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrInUse
		}
		return nil, err
	}
	return f, nil
}
