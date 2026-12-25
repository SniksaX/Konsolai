package pictures

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/SniksaX/Konsolai/internal/statedir"
)

var (
	sessionID = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z-]{0,63}$`)
	hashText  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func root() string { return filepath.Join(statedir.Dir(), "pictures") }

// ofProcess starts the folder name of a session without a row in a database.
// The pid follows, because its id counts from 1 in each process.
const ofProcess = "mem-"

// folder is where the files of a session are. "" is the conversation of a
// terminal without a database.
func folder(session string) (string, error) {
	if session != "" && !sessionID.MatchString(session) {
		return "", fmt.Errorf("pictures: %q is no session", session)
	}
	if session == "" {
		session = ofProcess + "0"
	}
	if strings.HasPrefix(session, ofProcess) {
		session += "-" + strconv.Itoa(os.Getpid())
	}
	return filepath.Join(root(), session), nil
}

var sweep sync.Once

// Save keeps the file of a checked picture.
func Save(session string, p Info, data []byte) error {
	dir, err := folder(session)
	if err != nil {
		return err
	}
	if !hashText.MatchString(p.Hash) {
		return fmt.Errorf("pictures: no hash")
	}
	sweep.Do(func() { removeOfProcesses(func(pid int) bool { return pid != os.Getpid() && alive(pid) }) })
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("pictures: %w", err)
	}
	// A rename, so that a reader never sees half a file.
	tmp, err := os.CreateTemp(dir, "new-*") // 0600
	if err != nil {
		return fmt.Errorf("pictures: %w", err)
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, p.Hash))
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("pictures: %w", err)
	}
	return nil
}

// Read returns the file of a picture of this session.
func Read(session, hash string) ([]byte, error) {
	dir, err := folder(session)
	if err != nil || !hashText.MatchString(hash) {
		return nil, fs.ErrNotExist
	}
	return os.ReadFile(filepath.Join(dir, hash))
}

// Delete removes all files of a session.
func Delete(session string) error {
	dir, err := folder(session)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// EndProcess removes the files of the sessions that end with this process.
func EndProcess() {
	removeOfProcesses(func(pid int) bool { return pid != os.Getpid() })
}

// removeOfProcesses also finds what a process left that could not end normally.
func removeOfProcesses(keep func(pid int) bool) {
	dirs, _ := filepath.Glob(filepath.Join(root(), ofProcess+"*-*"))
	for _, dir := range dirs {
		pid, err := strconv.Atoi(dir[strings.LastIndexByte(dir, '-')+1:])
		if err == nil && !keep(pid) {
			_ = os.RemoveAll(dir)
		}
	}
}

func alive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	// EPERM is a process of another user.
	return p.Signal(syscall.Signal(0)) == nil || runtime.GOOS == "windows"
}
