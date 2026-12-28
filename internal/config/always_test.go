package config

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/corestate"
)

func alwaysRuntime(t *testing.T, opts corestate.Options) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	SetRuntime(corestate.New(opts))
	t.Cleanup(func() { SetRuntime(nil) })
}

func yes() bool { return true }

func TestAlwaysHostsAreStoredForAProfile(t *testing.T) {
	alwaysRuntime(t, corestate.Options{})
	for _, host := range []string{"b.example", "A.example", "a.example"} {
		if err := AllowAlways("home", host); err != nil {
			t.Fatal(err)
		}
	}
	if got := AlwaysHosts("home"); !reflect.DeepEqual(got, []string{"a.example", "b.example"}) {
		t.Fatalf("%v", got)
	}
	if AlwaysHosts("work") != nil || AllowAlways("home", " ") == nil {
		t.Fatal("another profile, or no host")
	}
	path, err := AlwaysPath()
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", info, err)
	}
	if kind, ok := ProtectedKindOf(path); !ok || kind != ProtectedSecrets || !IsProtectedWritePath(path) {
		t.Fatal("a file tool may write the list")
	}
	if _, ok := ShellProtected("cat ~/.config/konsolai/remote-hosts"); !ok {
		t.Fatal("a command may name the list")
	}
	if err := TakeBackAlways("home", "A.example"); err != nil || !reflect.DeepEqual(AlwaysHosts("home"), []string{"b.example"}) {
		t.Fatalf("%v %v", AlwaysHosts("home"), err)
	}
	// A damaged list allows nothing, and the next answer repairs it.
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if AlwaysHosts("home") != nil {
		t.Fatal("a damaged list")
	}
	if err := AllowAlways("home", "c.example"); err != nil || len(AlwaysHosts("home")) != 1 {
		t.Fatal(err)
	}
}

func TestAlwaysForAHost(t *testing.T) {
	alwaysRuntime(t, corestate.Options{PerChat: true, RemoteInteractive: yes})
	p := allowRemoteProfile()
	p.Name = "home"
	answer, asked := false, 0
	in := func(chat string) RemoteScope {
		return RemoteScope{Chat: func() string { return chat }, Ask: func(string) (bool, error) { asked++; return answer, nil }}
	}
	call := func(chat string) error { return p.RemoteCallPolicyIn(in(chat), "main", "rm", false, false)() }
	agent := func(chat string) error { return p.RemoteCallPolicyNoPrompt(in(chat), "main", "rm")() }
	if call("no") == nil || asked != 1 {
		t.Fatal("a no")
	}
	if err := AllowAlways("home", allowRemoteHost); err != nil {
		t.Fatal(err)
	}
	if call("a") != nil || call("b") != nil || agent("c") != nil || asked != 1 {
		t.Fatalf("asked %d times", asked)
	}
	if call("no") == nil || agent("no") == nil || asked != 1 {
		t.Fatal("a chat with a no of its own sent something")
	}

	// The settings above it stay.
	off := p
	off.Privacy.AllowRemote = false
	roles := p
	roles.Privacy.RemoteRoles = []string{"fast"}
	other := p
	other.Name = "work"
	for name, c := range map[string]Config{"allow_remote is false": off, "a role that may not": roles} {
		if c.RemoteCallPolicyIn(in("a"), "main", "rm", false, false)() == nil {
			t.Error(name)
		}
	}
	if err := other.RemoteCallPolicyIn(in("a"), "main", "rm", false, false)(); err == nil || asked != 2 {
		t.Errorf("another profile: %v, asked %d times", err, asked)
	}

	// Taking it back also ends the yes that a chat gave by itself.
	answer = true
	remoteDecision().RememberChat("d", allowRemoteHost, true)
	if err := TakeBackAlways("home", strings.ToUpper(allowRemoteHost)); err != nil {
		t.Fatal(err)
	}
	if agent("d") == nil || agent("b") == nil {
		t.Fatal("an agent still may")
	}
	asked = 0
	if call("d") != nil || call("b") != nil || asked != 2 {
		t.Fatalf("asked %d times", asked)
	}
	if call("no") == nil || asked != 2 {
		t.Fatal("taking back turned a no into a question")
	}
}

// "Always" is an answer on the page. A terminal asks, and a run that cannot ask
// still needs --allow-remote.
func TestAlwaysIsForThePageOnly(t *testing.T) {
	asked := 0
	for name, opts := range map[string]corestate.Options{
		"terminal":  {RemoteInteractive: yes, RemotePrompt: func(string) (bool, error) { asked++; return false, nil }},
		"no answer": {PerChat: true},
		"a script":  {},
	} {
		alwaysRuntime(t, opts)
		p := allowRemoteProfile()
		if err := AllowAlways(p.Name, allowRemoteHost); err != nil {
			t.Fatal(err)
		}
		scope := RemoteScope{}
		if opts.PerChat {
			scope.Chat = func() string { return "a" }
		}
		if p.RemoteCallPolicyIn(scope, "main", "rm", true, false)() == nil {
			t.Errorf("%s: sent", name)
		}
	}
	if asked != 1 {
		t.Errorf("the terminal asked %d times", asked)
	}
}
