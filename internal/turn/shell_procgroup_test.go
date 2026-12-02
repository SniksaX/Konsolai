//go:build unix

package turn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// F14 at the turn level: a real Runner turn whose scripted model calls
// run_shell to start a background child must leave no child behind when the
// turn finishes, and must kill it when the turn is cancelled mid-command.
const turnProcDeadline = 5 * time.Second

// turnProcSpawnScript builds the background-child command; the child records a
// heartbeat and its pid, and the parent shell waits for that pid file before it
// exits, so the child is provably running when the tool call returns.
func turnProcSpawnScript(dir, suffix string) (cmd, pidPath string) {
	pidPath = filepath.Join(dir, "child"+suffix+".pid")
	heartbeatPath := filepath.Join(dir, "child"+suffix+".heartbeat")
	childLog := filepath.Join(dir, "child"+suffix+".log")
	cmd = fmt.Sprintf("sh -c 'echo tick >> %s; echo $$ > %s; while :; do sleep 0.02; echo tick >> %s; done' > %s 2>&1 & while [ ! -s %s ]; do sleep 0.001; done",
		heartbeatPath, pidPath, heartbeatPath, childLog, pidPath)
	return cmd, pidPath
}

// turnProcPollPID waits (deadline-bounded) for the child pid file.
func turnProcPollPID(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(turnProcDeadline)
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

// turnProcAlive reports whether one pid exists.
func turnProcAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// turnProcWaitGone fails when the child outlives the turn.
func turnProcWaitGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(turnProcDeadline)
	for turnProcAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("background child %d survived the turn (still alive after %s)", pid, turnProcDeadline)
		}
		<-time.After(5 * time.Millisecond)
	}
}

// turnProcKillCleanup never leaks a child from a failing (red) run.
func turnProcKillCleanup(t *testing.T, pidPath string) {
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

// turnProcRunner builds one real Runner over a throwaway profile.
func turnProcRunner(t *testing.T, replies ...llm.Message) *Runner {
	t.Helper()
	client := turnProcClient(t, replies)
	prof := config.Builtin()
	prof.Name = "turn-procgroup"
	prof.Agent.MaxSteps.Act = 6
	prof.UI.Stats = false
	prof.UI.Badge = false
	r := testRunner(t, client, autoConfirm{})
	r.Profile = prof
	return r
}

// turnProcClient serves the scripted replies.
func turnProcClient(t *testing.T, replies []llm.Message) *llm.Client {
	t.Helper()
	client, _, _ := testsupport.NewProvider(t, `{"intent":"act","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`, replies...)
	return client
}

// turnProcShellCall builds one run_shell tool call reply.
func turnProcShellCall(cmd string) llm.Message {
	args, err := json.Marshal(map[string]string{"cmd": cmd})
	if err != nil {
		panic(err)
	}
	return testsupport.Assistant(testsupport.ToolCall("shell-bg", "run_shell", string(args)))
}

func TestTurnRunShellBackgroundChildDoesNotSurviveTheTurn(t *testing.T) {
	root := t.TempDir()
	cmd, pidPath := turnProcSpawnScript(root, "")
	turnProcKillCleanup(t, pidPath)
	runner := turnProcRunner(t, turnProcShellCall(cmd), testsupport.FinishCall())
	res := runner.RunTurn(context.Background(), Request{
		Text: "start the background job", Intent: "act", Yes: true, New: true, Cwd: root, Plain: true,
	})
	if res.ExitCode != 0 {
		t.Fatalf("turn exit %d: %s", res.ExitCode, "want the historical finished turn")
	}
	pid := turnProcPollPID(t, pidPath)
	turnProcWaitGone(t, pid)
}

func TestTurnCancelledRunShellKillsTheBackgroundChild(t *testing.T) {
	root := t.TempDir()
	cmd, pidPath := turnProcSpawnScript(root, "-cancel")
	cmd += "; sleep 30"
	turnProcKillCleanup(t, pidPath)
	runner := turnProcRunner(t, turnProcShellCall(cmd), testsupport.FinishCall())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan Result, 1)
	go func() {
		done <- runner.RunTurn(ctx, Request{
			Text: "start and wait", Intent: "act", Yes: true, New: true, Cwd: root, Plain: true,
		})
	}()
	pid := turnProcPollPID(t, pidPath)
	cancel()
	select {
	case res := <-done:
		if res.ExitCode != 130 {
			t.Fatalf("cancelled turn exit %d, want 130", res.ExitCode)
		}
	case <-time.After(turnProcDeadline):
		t.Fatal("cancelled turn did not return within the deadline")
	}
	turnProcWaitGone(t, pid)
}
