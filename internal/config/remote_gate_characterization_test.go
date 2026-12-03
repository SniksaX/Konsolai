package config

import (
	"io"
	"strings"
	"testing"
)

// The remote gate is a process-wide decision today. These tests pin the
// remember/--yes/non-interactive/EOF contract the runtime refactor must keep.
func remoteGateTest(t *testing.T) {
	t.Helper()
	ResetRemoteState()
	t.Cleanup(ResetRemoteState)
	SetRemotePrompt(nil)
	SetRemoteInteractive(nil)
	SetRemoteGateHooks(nil, nil)
	t.Cleanup(func() {
		SetRemotePrompt(nil)
		SetRemoteInteractive(nil)
		SetRemoteGateHooks(nil, nil)
	})
}

func TestIntegratorRemoteGateAgreeIsRemembered(t *testing.T) {
	remoteGateTest(t)
	SetRemoteInteractive(func() bool { return true })
	prompts := 0
	SetRemotePrompt(func(host string) (bool, error) {
		prompts++
		if !strings.Contains(host, "203.0.113.9") {
			t.Errorf("host %q", host)
		}
		return true, nil
	})
	c := remoteProfile()
	if err := c.remoteCallError("main", "api", false); err != nil {
		t.Fatalf("first call: %v", err)
	}
	if err := c.remoteCallError("main", "api", false); err != nil {
		t.Fatalf("remembered agree: %v", err)
	}
	if prompts != 1 {
		t.Fatalf("prompts %d", prompts)
	}
}

func TestIntegratorRemoteGateDeclineIsRemembered(t *testing.T) {
	remoteGateTest(t)
	SetRemoteInteractive(func() bool { return true })
	prompts := 0
	SetRemotePrompt(func(string) (bool, error) { prompts++; return false, nil })
	c := remoteProfile()
	err := c.remoteCallError("main", "api", false)
	if err == nil || !strings.Contains(err.Error(), "remote use declined") {
		t.Fatalf("decline error %v", err)
	}
	err = c.remoteCallError("main", "api", false)
	if err == nil || !strings.Contains(err.Error(), "declined for this process") {
		t.Fatalf("remembered decline error %v", err)
	}
	if prompts != 1 {
		t.Fatalf("prompts %d", prompts)
	}
}

// TestIntegratorRemoteGateYesStillAsksPrompt pins the C1 privacy rule on the
// historical --yes path: the remote confirmation is never skipped by
// approve-all state, so the prompt is asked once and the explicit answer
// decides.
func TestIntegratorRemoteGateYesStillAsksPrompt(t *testing.T) {
	remoteGateTest(t)
	SetRemoteInteractive(func() bool { return true })
	prompts := 0
	SetRemotePrompt(func(string) (bool, error) { prompts++; return true, nil })
	if err := remoteProfile().remoteCallError("main", "api", true); err != nil {
		t.Fatalf("--yes with an explicit yes: %v", err)
	}
	if prompts != 1 {
		t.Fatalf("--yes asked %d times, want 1", prompts)
	}
}

func TestIntegratorRemoteGateNonInteractiveRefuses(t *testing.T) {
	remoteGateTest(t)
	SetRemoteInteractive(func() bool { return false })
	prompts := 0
	SetRemotePrompt(func(string) (bool, error) { prompts++; return true, nil })
	c := remoteProfile()
	err := c.remoteCallError("main", "api", false)
	if err == nil || !strings.Contains(err.Error(), "this run cannot read an answer (stdin is not a terminal)") {
		t.Fatalf("non-interactive error %v", err)
	}
	if err := c.remoteCallError("main", "api", false); err == nil || !strings.Contains(err.Error(), "this run cannot read an answer (stdin is not a terminal)") {
		t.Fatalf("second non-interactive error %v", err)
	}
	if prompts != 0 {
		t.Fatalf("non-interactive asked %d times", prompts)
	}
}

func TestIntegratorRemoteGateEOFDeclinesForTheProcess(t *testing.T) {
	remoteGateTest(t)
	SetRemoteInteractive(func() bool { return true })
	prompts := 0
	SetRemotePrompt(func(string) (bool, error) { prompts++; return false, io.EOF })
	c := remoteProfile()
	err := c.remoteCallError("main", "api", false)
	if err == nil || !strings.Contains(err.Error(), "got no answer") {
		t.Fatalf("EOF error %v", err)
	}
	err = c.remoteCallError("main", "api", false)
	if err == nil || !strings.Contains(err.Error(), "declined for this process") {
		t.Fatalf("remembered EOF error %v", err)
	}
	if prompts != 1 {
		t.Fatalf("prompts %d", prompts)
	}
}

func TestIntegratorRemoteGateHookOrder(t *testing.T) {
	remoteGateTest(t)
	SetRemoteInteractive(func() bool { return true })
	var order []string
	SetRemoteGateHooks(
		func() { order = append(order, "before") },
		func() { order = append(order, "after") },
	)
	SetRemotePrompt(func(string) (bool, error) {
		order = append(order, "ask")
		return true, nil
	})
	if err := remoteProfile().remoteCallError("main", "api", false); err != nil {
		t.Fatal(err)
	}
	want := "before,ask,after"
	if got := strings.Join(order, ","); got != want {
		t.Fatalf("hook order %q, want %q", got, want)
	}
}

func TestIntegratorRemoteGateLocalNeverAsks(t *testing.T) {
	remoteGateTest(t)
	prompts := 0
	SetRemotePrompt(func(string) (bool, error) { prompts++; return true, nil })
	c := Builtin()
	c.Models["local"] = Model{Endpoint: "http://127.0.0.1:9/v1"}
	c.Roles.Main = "local"
	if err := c.remoteCallError("main", "local", false); err != nil {
		t.Fatalf("local model: %v", err)
	}
	if prompts != 0 {
		t.Fatalf("local model asked %d times", prompts)
	}
}
