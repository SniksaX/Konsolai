package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// ErrNothingChanged ends a turn whose approved plan names files to change, when
// none of them and nothing else was changed. The user reads it as it is.
var ErrNothingChanged = errors.New("The plan was approved, but nothing was changed")

// PlanWatch finds out whether a turn with an approved plan changed anything. It
// compares the files themselves, because a command outside the sandbox or an
// MCP tool leaves no record. A nil one watches nothing.
type PlanWatch struct {
	mu sync.Mutex
	// root is set once a plan that names files was approved in this turn.
	root string
	// before has the first known state of each file, by its absolute path.
	before map[string]fileState
	// sure says that something changed that a comparison cannot show.
	sure bool
}

// fileState is one path at one moment. mode is empty when nobody knows it.
type fileState struct {
	sum, mode string
}

const (
	noFile = "none"
	// maxWatched bounds how much of a planned folder is compared.
	maxWatched = 5000
)

// approved remembers the files of a plan at the moment of the yes.
func (w *PlanWatch) approved(guard *safety.Guard, files []string) {
	if w == nil || guard == nil || len(files) == 0 {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.root = guard.Root()
	for _, f := range files {
		path := planAbs(f, w.root)
		state, ok := stateOf(path)
		if !ok || state.sum == noFile && strings.ContainsAny(f, "*?") {
			w.sure = true // nothing can be said about it
			continue
		}
		w.first(path, state)
	}
}

// changed notes one recorded change. Its path is below root or absolute.
func (w *PlanWatch) changed(root string, c tools.FileChange) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	state := fileState{sum: noFile}
	if c.ExistedBefore {
		state.sum = sumOf(c.Before)
	}
	if root == "" || strings.HasSuffix(c.Path, "/") || state.sum == c.AfterHash {
		w.sure = true // a folder, or something else than the content
		return
	}
	w.first(planAbs(c.Path, root), state)
}

func (w *PlanWatch) first(path string, state fileState) {
	if w.before == nil {
		w.before = map[string]fileState{}
	}
	if _, known := w.before[path]; !known {
		w.before[path] = state
	}
}

// Nothing reports that a plan with files was approved in this turn and that
// every file is as it was.
func (w *PlanWatch) Nothing() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.root == "" || w.sure {
		return false
	}
	for path, was := range w.before {
		now, ok := stateOf(path)
		if !ok || now.sum != was.sum || was.mode != "" && now.mode != was.mode {
			return false
		}
	}
	return true
}

// stateOf reads the state of a path. ok is false when it cannot be known.
func stateOf(path string) (s fileState, ok bool) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || err != nil && isBelowFile(path) {
		return fileState{sum: noFile}, true
	}
	if err != nil {
		return fileState{}, false
	}
	s.mode = info.Mode().String()
	switch {
	case info.Mode().IsRegular():
		f, err := os.Open(path)
		if err != nil {
			return fileState{}, false
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return fileState{}, false
		}
		s.sum = hex.EncodeToString(h.Sum(nil))
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(path)
		if err != nil {
			return fileState{}, false
		}
		s.sum = sumOf([]byte(target))
	case info.IsDir():
		if s.sum, ok = folderSum(path); !ok {
			return fileState{}, false
		}
	default:
		return fileState{}, false
	}
	return s, true
}

// isBelowFile reports a path that cannot exist, because a parent is a file.
func isBelowFile(path string) bool {
	info, err := os.Stat(filepath.Dir(path))
	return err == nil && !info.IsDir()
}

// folderSum stands for the names, sizes and times of what is in a folder.
func folderSum(dir string) (string, bool) {
	h, n := sha256.New(), 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if n++; n > maxWatched {
			return fs.ErrInvalid
		}
		if d.IsDir() {
			_, err = io.WriteString(h, path+"/\x00")
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		_, err = io.WriteString(h, path+"\x00"+info.Mode().String()+"\x00"+info.ModTime().UTC().Format(time.RFC3339Nano)+"\x00"+strconv.FormatInt(info.Size(), 10)+"\x00")
		return err
	})
	return hex.EncodeToString(h.Sum(nil)), err == nil
}

func sumOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
