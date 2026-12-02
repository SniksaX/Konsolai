//go:build unix

package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// F14 process-group proof for one run_shell call. A child started with "&" must
// not outlive the call that spawned it. The tests use a plain shell one-liner
// that writes its pid and a heartbeat file, so "still running" is observed
// without network ports or helper binaries.
const procGroupDeadline = 5 * time.Second

// procGroupSpawnScript builds a command that backgrounds one looping child,
// redirects its output to a file (so it cannot hold the tool's stdout pipe) and
// records the child's pid.
func procGroupSpawnScript(dir string) (cmd, pidPath, heartbeatPath string) {
	pidPath = filepath.Join(dir, "child.pid")
	heartbeatPath = filepath.Join(dir, "child.heartbeat")
	childLog := filepath.Join(dir, "child.log")
	// The child records a heartbeat first, then its pid; the parent shell only
	// exits once that pid file exists, so the call can never return before the
	// child really started (and a pre-fix run reliably observes it alive).
	cmd = fmt.Sprintf("sh -c 'echo tick >> %s; echo $$ > %s; while :; do sleep 0.02; echo tick >> %s; done' > %s 2>&1 & while [ ! -s %s ]; do sleep 0.001; done",
		heartbeatPath, pidPath, heartbeatPath, childLog, pidPath)
	return cmd, pidPath, heartbeatPath
}

// procGroupTool builds the real run_shell tool over one guard root.
func procGroupTool(t *testing.T, root string) Tool {
	t.Helper()
	guard, err := safety.NewAt(root, root)
	if err != nil {
		t.Fatal(err)
	}
	tool, ok := NewRegistry(guard, io.Discard, nil, nil, nil).Get("run_shell")
	if !ok {
		t.Fatal("missing run_shell tool")
	}
	return tool
}

// procGroupRunAction prepares and runs one shell command in root.
func procGroupRunAction(t *testing.T, root, cmd string, timeoutSec int) (Result, error) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"cmd": cmd, "timeout_sec": timeoutSec})
	if err != nil {
		t.Fatal(err)
	}
	act, err := procGroupTool(t, root).Prepare(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	return act.Run(context.Background())
}

// procGroupPollPID waits for the pid file the background child's parent writes.
func procGroupPollPID(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(procGroupDeadline)
	for {
		raw, err := os.ReadFile(path)
		if err == nil {
			pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
			if err == nil && pid > 0 {
				return pid
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("background child pid never appeared in %s", path)
		}
		<-time.After(5 * time.Millisecond)
	}
}

// procGroupWaitFile waits for one file the background child writes.
func procGroupWaitFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(procGroupDeadline)
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("background child never wrote %s", path)
		}
		<-time.After(5 * time.Millisecond)
	}
}

// procGroupAlive reports whether one pid exists.
func procGroupAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// procGroupWaitGone waits until the pid is gone, and fails the test when it
// outlives the deadline.
func procGroupWaitGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(procGroupDeadline)
	for procGroupAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("background child %d survived the run_shell call (still alive after %s)", pid, procGroupDeadline)
		}
		<-time.After(5 * time.Millisecond)
	}
}

// procGroupKillCleanup makes sure a failing (red) test never leaks the child.
func procGroupKillCleanup(t *testing.T, pidPath string) {
	t.Helper()
	t.Cleanup(func() {
		raw, err := os.ReadFile(pidPath)
		if err != nil {
			return
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err != nil || pid <= 0 {
			return
		}
		_ = syscall.Kill(pid, syscall.SIGKILL)
	})
}

func TestShellBackgroundChildDoesNotSurviveTheCall(t *testing.T) {
	root := t.TempDir()
	cmd, pidPath, heartbeatPath := procGroupSpawnScript(root)
	procGroupKillCleanup(t, pidPath)

	start := time.Now()
	res, err := procGroupRunAction(t, root, cmd, 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("spawn command failed: %s", res.Output)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("the call took %s; a redirected background child must not hold the call", elapsed)
	}
	// The captured output is unchanged: the child wrote to its own file.
	if res.Output != "exit_code: 0\n" || res.Meta != "exit 0" {
		t.Fatalf("output %q meta %q, want the historical exit line", res.Output, res.Meta)
	}
	pid := procGroupPollPID(t, pidPath)
	procGroupWaitFile(t, heartbeatPath)
	procGroupWaitGone(t, pid)
}

func TestShellNonzeroExitStillKillsTheBackgroundChild(t *testing.T) {
	root := t.TempDir()
	cmd, pidPath, _ := procGroupSpawnScript(root)
	cmd += "; exit 3"
	procGroupKillCleanup(t, pidPath)

	res, err := procGroupRunAction(t, root, cmd, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || res.Meta != "exit 3" || !strings.Contains(res.Output, "exit_code: 3") {
		t.Fatalf("nonzero result %+v, want the historical exit 3 line", res)
	}
	pid := procGroupPollPID(t, pidPath)
	procGroupWaitGone(t, pid)
}

func TestShellTimeoutKillsTheBackgroundChild(t *testing.T) {
	root := t.TempDir()
	cmd, pidPath, _ := procGroupSpawnScript(root)
	cmd += "; sleep 5"
	procGroupKillCleanup(t, pidPath)

	res, err := procGroupRunAction(t, root, cmd, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || res.Meta != "timed out 1s" || !strings.Contains(res.Output, "timed out after 1s") {
		t.Fatalf("timeout result %+v, want the historical timeout line", res)
	}
	pid := procGroupPollPID(t, pidPath)
	procGroupWaitGone(t, pid)
}

func TestShellCancellationKillsTheBackgroundChild(t *testing.T) {
	root := t.TempDir()
	cmd, pidPath, _ := procGroupSpawnScript(root)
	cmd += "; sleep 30"
	procGroupKillCleanup(t, pidPath)
	raw, err := json.Marshal(map[string]any{"cmd": cmd})
	if err != nil {
		t.Fatal(err)
	}
	act, err := procGroupTool(t, root).Prepare(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	wg.Add(1)
	var runErr error
	go func() {
		defer wg.Done()
		_, runErr = act.Run(ctx)
	}()

	pid := procGroupPollPID(t, pidPath)
	cancel()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(procGroupDeadline):
		t.Fatal("cancelled run_shell did not return within the deadline")
	}
	if !errors.Is(runErr, context.Canceled) {
		t.Fatalf("cancelled run_shell err %v, want context.Canceled (unchanged cancel contract)", runErr)
	}
	procGroupWaitGone(t, pid)
}
