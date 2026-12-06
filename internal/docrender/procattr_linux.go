//go:build linux

package docrender

import "syscall"

// childAttr returns the process attributes for a render child. Pdeathsig makes
// the kernel kill the child when this process dies, so an aborted export never
// leaves a browser behind.
func childAttr(setpgid bool) *syscall.SysProcAttr {
	attr := &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if setpgid {
		attr.Setpgid = true
	}
	return attr
}
