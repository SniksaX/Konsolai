package config

import (
	"strings"
	"testing"
)

// The scout remote gate never prompts: each state of the process decision is
// answered without a question.
func TestScoutRemotePolicyNeverPrompts(t *testing.T) {
	interactive := true
	cases := []struct {
		name    string
		setup   func(p *Config)
		decide  func()
		wantErr string
	}{
		{name: "not asked", wantErr: "never asks"},
		{name: "declined", decide: func() { remoteDecision().Remember(allowRemoteHost, false) }, wantErr: "never asks"},
		{name: "agreed", decide: func() { remoteDecision().Remember(allowRemoteHost, true) }},
		{name: "token cap reached", setup: func(p *Config) { p.Privacy.SessionTokenCap = 10 },
			decide: func() { remoteDecision().Remember(allowRemoteHost, true); remoteDecision().NoteTokens(11) }, wantErr: "session_token_cap"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prompts := 0
			allowRemoteRuntime(t, &interactive, &prompts, true)
			p := allowRemoteProfile()
			if tc.setup != nil {
				tc.setup(&p)
			}
			if tc.decide != nil {
				tc.decide()
			}
			err := p.RemoteCallPolicyNoPrompt(RemoteScope{}, "main", "rm")()
			if prompts != 0 {
				t.Fatalf("the scout gate asked %d times", prompts)
			}
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) || !IsRemoteRefusal(err) {
				t.Fatalf("err = %v, want a refusal containing %q", err, tc.wantErr)
			}
		})
	}
}

// Q3 at runtime: a scout model on another public host is refused even after
// the process agreed to remote use for the main host.
func TestScoutRemotePolicyRefusesOtherPublicHost(t *testing.T) {
	interactive := true
	prompts := 0
	allowRemoteRuntime(t, &interactive, &prompts, true)
	remoteDecision().Remember(allowRemoteHost, true)
	p := allowRemoteProfile()
	p.Models["far"] = Model{Endpoint: "https://198.51.100.7/v1", Model: "f"}
	p.Models["near"] = Model{Endpoint: "http://" + allowRemoteHost + "/v1", Model: "n"}
	if err := p.RemoteCallPolicyNoPrompt(RemoteScope{}, "main", "far")(); err == nil || !strings.Contains(err.Error(), "198.51.100.7") {
		t.Fatalf("other public host allowed: %v", err)
	}
	if err := p.RemoteCallPolicyNoPrompt(RemoteScope{}, "main", "near")(); err != nil {
		t.Fatalf("same host refused: %v", err)
	}
	if prompts != 0 {
		t.Fatalf("asked %d times", prompts)
	}
}
