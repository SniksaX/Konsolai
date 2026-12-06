//go:build linux

package mcp

import (
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// processGone waits for a pidfd to report the exit. A pidfd becomes readable
// when the process exits, so this needs no scheduling sleep.
func processGone(t *testing.T, pid int) {
	t.Helper()
	if pid <= 0 {
		t.Fatalf("bad pid %d", pid)
	}
	fd, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		t.Fatalf("pidfd open %d: %v", pid, err)
	}
	defer unix.Close(fd)
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	if _, err := unix.Poll(fds, 10000); err != nil {
		t.Fatalf("poll pid %d: %v", pid, err)
	}
	if fds[0].Revents&unix.POLLIN == 0 {
		t.Fatalf("process %d is still running", pid)
	}
}
