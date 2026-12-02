//go:build !unix

package tools

import "os/exec"

// The shell tool runs bash, so it is Unix-only in practice; this fallback keeps
// the package buildable on a platform without Unix process groups. Cancellation
// kills the direct child as before, but background children cannot be reached
// as a group and may survive their call (documented in docs/safety.md).
func prepareProcessGroup(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return cmd.Process.Kill()
	}
}

// terminateProcessGroup is a no-op where process groups are unavailable.
func terminateProcessGroup(*exec.Cmd) {}
