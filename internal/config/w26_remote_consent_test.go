package config

// WEB-26: the remote consent is interactive only where the answer is actually
// read, EOF is not remembered when the run could not have been answered, the
// refusal is classified for exit code 6, and only the REPL gets the
// "/remote allow" recovery hint.

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/corestate"
)

func w26Runtime(t *testing.T, interactive bool, prompt func(string) (bool, error)) *corestate.Runtime {
	t.Helper()
	rt := corestate.New(corestate.Options{
		RemoteInteractive: func() bool { return interactive },
		RemotePrompt:      prompt,
	})
	SetRuntime(rt)
	t.Cleanup(func() { SetRuntime(nil) })
	return rt
}

func TestW26UnanswerableRefusalIsClassifiedAndNamesTheFlag(t *testing.T) {
	prompts := 0
	w26Runtime(t, false, func(string) (bool, error) { prompts++; return true, nil })
	err := allowRemoteProfile().RemoteCallPolicyConsent("main", "rm", false, false)()
	if err == nil {
		t.Fatal("an unanswerable run without --allow-remote was allowed")
	}
	if !IsRemoteRefusal(err) {
		t.Fatalf("refusal is not classified for exit code 6: %v", err)
	}
	for _, want := range []string{"this run cannot read an answer (stdin is not a terminal)", "--allow-remote", allowRemoteHost, "privacy.allow_remote"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("refusal %q misses %q", err, want)
		}
	}
	if prompts != 0 {
		t.Fatalf("an unanswerable run asked %d times", prompts)
	}
}

func TestW26EOFWithoutAnAnswerIsNotRemembered(t *testing.T) {
	// The runtime claims a terminal (so the gate chooses to ask), but the answer
	// stream returns EOF and reports that it cannot be read: the refusal must not
	// be remembered as a decline.
	rt := w26Runtime(t, true, func(string) (bool, error) { return false, io.EOF })
	rt.Remote().SetInteractive(func() bool { return false })
	err := allowRemoteProfile().RemoteCallPolicyConsent("main", "rm", false, false)()
	if err == nil {
		t.Fatal("an unanswerable EOF run was allowed")
	}
	if !strings.Contains(err.Error(), "this run cannot read an answer (stdin is not a terminal)") {
		t.Fatalf("EOF refusal is not the non-interactive message: %v", err)
	}
	if asked, agreed, _ := rt.Remote().Snapshot(allowRemoteHost); asked || agreed {
		t.Fatalf("an unanswerable EOF was remembered: asked=%v agreed=%v", asked, agreed)
	}
	// A later run that can answer is still asked.
	prompts := 0
	w26Runtime(t, true, func(string) (bool, error) { prompts++; return true, nil })
	if err := allowRemoteProfile().RemoteCallPolicyConsent("main", "rm", false, false)(); err != nil {
		t.Fatalf("a new run was refused because of the unanswerable EOF: %v", err)
	}
	if prompts != 1 {
		t.Fatalf("a new run asked %d times, want 1", prompts)
	}
}

func TestW26DeclineHintIsReplOnly(t *testing.T) {
	// One-shot: no REPL slash command in the message.
	w26Runtime(t, true, func(string) (bool, error) { return false, nil })
	err := allowRemoteProfile().RemoteCallPolicyConsent("main", "rm", false, false)()
	if err == nil || strings.Contains(err.Error(), "/remote allow") {
		t.Fatalf("one-shot decline suggests a REPL command: %v", err)
	}
	if !strings.Contains(err.Error(), "restart konsolai to ask again") {
		t.Fatalf("one-shot decline lost its recovery wording: %v", err)
	}
	// REPL: the slash-command hint is kept.
	rt := corestate.New(corestate.Options{
		RemoteInteractive: func() bool { return true },
		RemotePrompt:      func(string) (bool, error) { return false, nil },
		RemoteCommandHint: true,
	})
	SetRuntime(rt)
	t.Cleanup(func() { SetRuntime(nil) })
	err = allowRemoteProfile().RemoteCallPolicyConsent("main", "rm", false, false)()
	if err == nil || !strings.Contains(err.Error(), "/remote allow") {
		t.Fatalf("REPL decline lost the /remote allow hint: %v", err)
	}
	if !IsRemoteRefusal(err) {
		t.Fatalf("decline is not classified for exit code 6: %v", err)
	}
}

func TestW26RemotePolicyRefusalsAreClassified(t *testing.T) {
	interactive := false
	prompts := 0
	w26Runtime(t, interactive, func(string) (bool, error) { prompts++; return true, nil })
	profile := allowRemoteProfile()
	profile.Privacy.AllowRemote = false
	if err := profile.RemoteCallPolicyConsent("main", "rm", false, true)(); err == nil || !IsRemoteRefusal(err) {
		t.Fatalf("privacy refusal classification: %v", err)
	}
	profile = allowRemoteProfile()
	profile.Privacy.RemoteRoles = []string{"fast"}
	if err := profile.RemoteCallPolicyConsent("main", "rm", false, true)(); err == nil || !IsRemoteRefusal(err) {
		t.Fatalf("role refusal classification: %v", err)
	}
	if errors.Is(io.EOF, nil) {
		t.Fatal("unreachable")
	}
	if prompts != 0 {
		t.Fatalf("policy-only refusals asked %d times", prompts)
	}
}
