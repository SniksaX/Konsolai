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
