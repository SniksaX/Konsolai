//go:build unix && !linux

package docrender

import "syscall"

// childAttr returns the process attributes for a render child. Only Linux has
// Pdeathsig, so on other Unix systems (macOS) the child is killed through its
// process group on timeout or cancel, but a hard crash of this process can leave
// the child running.
func childAttr(setpgid bool) *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: setpgid}
}
