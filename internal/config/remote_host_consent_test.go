package config

import (
	"reflect"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/corestate"
)

// An answer covers the host it was given for, and no other.
func TestRemoteConsentIsPerHost(t *testing.T) {
	const other = "198.51.100.7"
	var asked []string
	SetRuntime(corestate.New(corestate.Options{
		RemoteInteractive: func() bool { return true },
		RemotePrompt: func(host string) (bool, error) {
			asked = append(asked, host)
			return host == allowRemoteHost, nil
		},
	}))
	t.Cleanup(func() { SetRuntime(nil) })
	p := allowRemoteProfile()
	p.Models["same"] = Model{Endpoint: "http://" + strings.ToUpper(allowRemoteHost) + "/other/v1", Model: "s"}
	p.Models["far"] = Model{Endpoint: "https://" + other + "/v1", Model: "f"}
	call := func(model string) error { return p.RemoteCallPolicy("main", model, false)() }

	if err := call("rm"); err != nil {
		t.Fatal(err)
	}
	if err := call("same"); err != nil {
		t.Fatalf("another model on the agreed host: %v", err)
	}
	for i := 0; i < 2; i++ {
		if err := call("far"); err == nil || !IsRemoteRefusal(err) {
			t.Fatalf("a second host used the first host's consent: %v", err)
		}
	}
	if err := call("rm"); err != nil {
		t.Fatalf("a no for one host revoked the other: %v", err)
	}
	if want := []string{allowRemoteHost, other}; !reflect.DeepEqual(asked, want) {
		t.Fatalf("asked %v, want %v", asked, want)
	}
}

// Where chats run side by side, a yes counts for its chat. A call that does not
// say its chat, and an agent of another chat, are refused without a question.
func TestARemoteAnswerOfAChat(t *testing.T) {
	SetRuntime(corestate.New(corestate.Options{PerChat: true, RemoteInteractive: func() bool { return true }}))
	t.Cleanup(func() { SetRuntime(nil) })
	p := allowRemoteProfile()
	asked := 0
	in := func(chat string) RemoteScope {
		return RemoteScope{Chat: func() string { return chat }, Ask: func(string) (bool, error) { asked++; return true, nil }}
	}
	if err := p.RemoteCallPolicyIn(in("a"), "main", "rm", false, false)(); err != nil || asked != 1 {
		t.Fatalf("a yes: %v, asked %d times", err, asked)
	}
	if err := p.RemoteCallPolicyNoPrompt(in("a"), "main", "rm")(); err != nil {
		t.Fatalf("an agent of the same chat: %v", err)
	}
	for name, call := range map[string]func() error{
		"an agent of another chat": p.RemoteCallPolicyNoPrompt(in("b"), "main", "rm"),
		"an agent without a chat":  p.RemoteCallPolicyNoPrompt(RemoteScope{}, "main", "rm"),
		"a call without a chat":    p.RemoteCallPolicyConsent("main", "rm", true, false),
	} {
		if err := call(); err == nil {
			t.Errorf("%s was allowed", name)
		}
	}
	if asked != 1 {
		t.Fatalf("asked %d times", asked)
	}
}
