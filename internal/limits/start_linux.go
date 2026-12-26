package limits

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// A command on the machine must have its memory priority before it runs: a
// process that it starts takes over the value of that moment. So Konsolai's own
// program starts first in the new process, sets the value for itself and then
// becomes the command. The process id, the environment, the open files and the
// process group stay as they are.

// firstStep is the name that the program is started with then.
const firstStep = "konsolai-first-step"

func init() {
	if len(os.Args) < 3 || os.Args[0] != firstStep {
		return
	}
	setOOMScore(os.Getpid())
	path := os.Args[1]
	err := syscall.Exec(path, os.Args[2:], os.Environ())
	fmt.Fprintf(os.Stderr, "konsolai: %s: %v\n", path, err)
	os.Exit(126)
}

// startWithPriority starts cmd like cmd.Start. early says that the command had
// the priority from its first moment.
func startWithPriority(cmd *exec.Cmd) (early bool, err error) {
	file := cmd.Path
	if !filepath.IsAbs(file) {
		file = filepath.Join(cmd.Dir, file)
	}
	// What cannot run fails here with the usual error.
	if cmd.Err != nil || unix.Access(file, unix.X_OK) != nil || unix.Access("/proc/self/exe", unix.X_OK) != nil {
		return false, cmd.Start()
	}
	path, args := cmd.Path, cmd.Args
	argv := args
	if len(argv) == 0 {
		argv = []string{path}
	}
	cmd.Path, cmd.Args = "/proc/self/exe", append([]string{firstStep, path}, argv...)
	err = cmd.Start()
	cmd.Path, cmd.Args = path, args
	return true, err
}
