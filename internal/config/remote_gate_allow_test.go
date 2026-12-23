package config

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/corestate"
)

// G2(a): the --allow-remote entry consent at the remote gate. The consent is a
// process-scoped explicit opt-in for a NON-interactive run; a TTY still asks,
// privacy.allow_remote=false and the role/token rules still win, and an earlier
// explicit decline for this process is not overridden.
const allowRemoteHost = "203.0.113.9"

// allowRemoteProfile is a profile whose main model is a remote, allowed host.
func allowRemoteProfile() Config {
	p := Builtin()
	p.Models["rm"] = Model{Endpoint: "http://" + allowRemoteHost + "/v1", Model: "m"}
	p.Roles.Main = "rm"
	p.Privacy.AllowRemote = true
	return p
}

// allowRemoteRuntime installs one runtime for the gate, with a prompt counter.
func allowRemoteRuntime(t *testing.T, interactive *bool, prompts *int, answer bool) *corestate.Runtime {
	t.Helper()
	rt := corestate.New(corestate.Options{
		RemoteInteractive: func() bool { return *interactive },
		RemotePrompt: func(host string) (bool, error) {
			*prompts++
			if host != allowRemoteHost {
				t.Fatalf("prompt host %q", host)
			}
			return answer, nil
		},
	})
	SetRuntime(rt)
	t.Cleanup(func() { SetRuntime(nil) })
	return rt
}

func TestRemoteCallPolicyAllowRemoteConsentsNonInteractive(t *testing.T) {
	interactive := false
	prompts := 0
	rt := allowRemoteRuntime(t, &interactive, &prompts, false)
	err := allowRemoteProfile().RemoteCallPolicyConsent("main", "rm", false, true)()
	if err != nil {
		t.Fatalf("consented non-interactive call: %v", err)
	}
	if prompts != 0 {
		t.Fatalf("--allow-remote asked the confirmation %d times", prompts)
	}
	asked, agreed, _ := rt.Remote().Snapshot(allowRemoteHost)
	if !asked || !agreed {
		t.Fatalf("consent not remembered: asked=%v agreed=%v", asked, agreed)
	}
	// The consent is process-scoped and remembered: a second call is silent.
	if err := allowRemoteProfile().RemoteCallPolicyConsent("main", "rm", false, true)(); err != nil {
		t.Fatalf("remembered consent: %v", err)
	}
	if prompts != 0 {
		t.Fatalf("remembered consent asked %d times", prompts)
	}
}

func TestRemoteCallPolicyWithoutAllowRemoteRefusesNonInteractive(t *testing.T) {
	interactive := false
	prompts := 0
	rt := allowRemoteRuntime(t, &interactive, &prompts, true)
	err := allowRemoteProfile().RemoteCallPolicyConsent("main", "rm", false, false)()
	if err == nil {
		t.Fatal("a non-interactive run without --allow-remote approved the remote call")
	}
	msg := err.Error()
	for _, want := range []string{"--allow-remote", allowRemoteHost, "this run cannot read an answer (stdin is not a terminal)"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("refusal %q misses %q", msg, want)
		}
	}
	if prompts != 0 {
		t.Fatalf("the non-interactive refusal prompted %d times", prompts)
	}
	asked, agreed, _ := rt.Remote().Snapshot(allowRemoteHost)
	if asked || agreed {
		t.Fatalf("the refusal remembered a decision: asked=%v agreed=%v", asked, agreed)
	}
}

func TestRemoteCallPolicyTTYStillAsksEvenWithAllowRemote(t *testing.T) {
	interactive := true
	prompts := 0
	allowRemoteRuntime(t, &interactive, &prompts, false)
	err := allowRemoteProfile().RemoteCallPolicyConsent("main", "rm", true, true)()
	if err == nil || !strings.Contains(err.Error(), "remote use declined") {
		t.Fatalf("TTY decline with --allow-remote: %v", err)
	}
	if prompts != 1 {
		t.Fatalf("TTY prompt count %d, want the explicit question once", prompts)
	}
}

func TestRemoteCallPolicyAllowRemoteCannotOverrideDecline(t *testing.T) {
	interactive := true
	prompts := 0
	allowRemoteRuntime(t, &interactive, &prompts, false)
	// The user explicitly declines on the TTY.
	if err := allowRemoteProfile().RemoteCallPolicyConsent("main", "rm", false, false)(); err == nil {
		t.Fatal("an explicit no allowed the remote call")
	}
	if prompts != 1 {
		t.Fatalf("prompts %d", prompts)
	}
	// A later consent (the process flag) cannot undo the explicit decline.
	interactive = false
	err := allowRemoteProfile().RemoteCallPolicyConsent("main", "rm", false, true)()
	if err == nil || !strings.Contains(err.Error(), "declined for this process") {
		t.Fatalf("--allow-remote overrode an explicit decline: %v", err)
	}
	if prompts != 1 {
		t.Fatalf("the remembered decline asked again: %d", prompts)
	}
}

func TestRemoteCallPolicyAllowRemoteCannotOverridePrivacy(t *testing.T) {
	interactive := false
	prompts := 0
	rt := allowRemoteRuntime(t, &interactive, &prompts, true)
	p := allowRemoteProfile()
	p.Privacy.AllowRemote = false
	err := p.RemoteCallPolicyConsent("main", "rm", false, true)()
	if err == nil || !strings.Contains(err.Error(), "privacy.allow_remote") {
		t.Fatalf("privacy.allow_remote=false with --allow-remote: %v", err)
	}
	if prompts != 0 {
		t.Fatalf("privacy refusal asked %d times", prompts)
	}
	if asked, agreed, _ := rt.Remote().Snapshot(allowRemoteHost); asked || agreed {
		t.Fatalf("privacy refusal remembered a decision: asked=%v agreed=%v", asked, agreed)
	}
}

func TestRemoteCallPolicyAllowRemoteCannotOverrideTokenCap(t *testing.T) {
	interactive := false
	prompts := 0
	rt := allowRemoteRuntime(t, &interactive, &prompts, true)
	rt.Remote().NoteTokens(1000)
	p := allowRemoteProfile()
	p.Privacy.SessionTokenCap = 10
	err := p.RemoteCallPolicyConsent("main", "rm", false, true)()
	if err == nil || !strings.Contains(err.Error(), "session_token_cap") {
		t.Fatalf("session token cap with --allow-remote: %v", err)
	}
}

func TestRemoteCallPolicySignatureStaysBackwardsCompatible(t *testing.T) {
	interactive := false
	prompts := 0
	allowRemoteRuntime(t, &interactive, &prompts, true)
	// The historical helper is the consent-less gate: it still refuses a
	// non-interactive call and names the flag.
	err := allowRemoteProfile().RemoteCallPolicy("main", "rm", false)()
	if err == nil || !strings.Contains(err.Error(), "--allow-remote") {
		t.Fatalf("historical helper with a non-interactive run: %v", err)
	}
	// The config-less gate (remoteCallError) keeps its three-argument shape.
	if err := allowRemoteProfile().remoteCallError("main", "rm", false); err == nil {
		t.Fatal("remoteCallError seam no longer refuses the non-interactive call")
	}
}
