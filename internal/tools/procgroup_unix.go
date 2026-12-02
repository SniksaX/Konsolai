//go:build unix

package tools

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
)

// F14: one run_shell call owns the process group it creates. The direct child
// (bash) starts in a new group, context cancellation still kills that whole
// group exactly as before (so the cancelled/timeout contract is unchanged), and
// when the call ends for any reason the group is terminated: SIGTERM, a bounded
// grace, then SIGKILL and a bounded reap wait. A child started with "&" can
// therefore never outlive the tool call.
const (
	// procGroupTermGrace bounds how long a leftover child gets after SIGTERM.
	procGroupTermGrace = 250 * time.Millisecond
	// procGroupKillGrace bounds the wait after SIGKILL.
	procGroupKillGrace = time.Second
	// procGroupPoll is the poll interval of both bounded waits.
	procGroupPoll = 5 * time.Millisecond
)

// prepareProcessGroup puts the command in its own process group and keeps the
// historical cancellation behaviour: an interrupted command's group is killed
// immediately, so a timeout's captured exit code does not change.
func prepareProcessGroup(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// terminateProcessGroup terminates every process still left in the call's group
// after the direct child exited (normally, with an error or after a timeout).
// It is idempotent, never returns an error and never blocks longer than the two
// bounded graces.
func terminateProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pgid := cmd.Process.Pid
	if pgid <= 0 || processGroupGone(pgid) {
		return
	}
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	if waitProcessGroupGone(pgid, procGroupTermGrace) {
		return
	}
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	waitProcessGroupGone(pgid, procGroupKillGrace)
}

// processGroupGone reports whether the group has no live members left.
func processGroupGone(pgid int) bool {
	return errors.Is(syscall.Kill(-pgid, 0), syscall.ESRCH)
}

// waitProcessGroupGone polls until the group is empty or the grace elapsed. It
// reports whether the group is gone.
func waitProcessGroupGone(pgid int, grace time.Duration) bool {
	deadline := time.Now().Add(grace)
	for {
		if processGroupGone(pgid) {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(procGroupPoll)
	}
}
