//go:build unix && !linux

package mcp

import (
	"syscall"
	"testing"
	"time"
)

// processGone waits for the process to exit. Only Linux has pidfd, so other
// Unix systems poll kill(pid, 0) until the process is gone, within 10 seconds.
func processGone(t *testing.T, pid int) {
	t.Helper()
	if pid <= 0 {
		t.Fatalf("bad pid %d", pid)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("process %d is still running", pid)
}
