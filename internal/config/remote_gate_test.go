package config

import (
	"strings"
	"testing"
)

func remoteProfile() Config {
	c := Builtin()
	c.Models["api"] = Model{Endpoint: "http://203.0.113.9/v1", APIKeyEnv: "KONSOLAI_TEST_KEY"}
	c.Roles.Main = "api"
	return c
}

func TestRemoteGatePolicyChecks(t *testing.T) {
	ResetRemoteState()
	t.Cleanup(ResetRemoteState)
	SetRemotePrompt(func(string) (bool, error) { return false, nil })
	SetRemoteInteractive(func() bool { return false })
	t.Cleanup(func() { SetRemotePrompt(nil); SetRemoteInteractive(nil) })

	c := remoteProfile()
	c.Privacy.AllowRemote = false
	err := c.remoteCallError("main", "api", true)
	if err == nil || !strings.Contains(err.Error(), "privacy.allow_remote") || !strings.Contains(err.Error(), `"api"`) {
		t.Fatalf("allow_remote error: %v", err)
	}

	c = remoteProfile()
	c.Privacy.RemoteRoles = []string{"fast"}
	err = c.remoteCallError("main", "api", true)
	if err == nil || !strings.Contains(err.Error(), "privacy.remote_roles") {
		t.Fatalf("remote_roles error: %v", err)
	}

	// C1 privacy: --yes alone never approves the remote confirmation. Without a
	// TTY the gate refuses instead of silently allowing the remote call.
	c = remoteProfile()
	err = c.remoteCallError("main", "api", true)
	if err == nil || !strings.Contains(err.Error(), "this run cannot read an answer (stdin is not a terminal)") {
		t.Fatalf("--yes without a TTY should refuse: %v", err)
	}

	// A TTY asks even with --yes; the explicit answer decides.
	ResetRemoteState()
	SetRemoteInteractive(func() bool { return true })
	t.Cleanup(func() { SetRemoteInteractive(nil) })
	prompts := 0
	SetRemotePrompt(func(host string) (bool, error) {
		prompts++
		if !strings.Contains(host, "203.0.113.9") {
			t.Fatalf("prompt host %q", host)
		}
		return true, nil
	})
	c = remoteProfile()
	if err := c.remoteCallError("main", "api", true); err != nil {
		t.Fatalf("explicit yes: %v", err)
	}
	if prompts != 1 {
		t.Fatalf("--yes asked %d times, want the explicit question", prompts)
	}
}

func TestRemoteGateTokenCap(t *testing.T) {
	ResetRemoteState()
	t.Cleanup(ResetRemoteState)
	c := remoteProfile()
	c.Privacy.SessionTokenCap = 10
	NoteRemoteUsage(11)
	err := c.remoteCallError("main", "api", true)
	if err == nil || !strings.Contains(err.Error(), "privacy.session_token_cap") {
		t.Fatalf("cap error: %v", err)
	}
}

func TestRemoteGateDeclinedIsRemembered(t *testing.T) {
	ResetRemoteState()
	t.Cleanup(ResetRemoteState)
	SetRemoteInteractive(func() bool { return false })
	t.Cleanup(func() { SetRemoteInteractive(nil) })
	c := remoteProfile()
	c.Privacy.AllowRemote = true
	// Non-interactive test process: without --yes the call must be refused.
	err := c.remoteCallError("main", "api", false)
	if err == nil || !strings.Contains(err.Error(), "this run cannot read an answer (stdin is not a terminal)") {
		t.Fatalf("non-interactive error: %v", err)
	}
}
