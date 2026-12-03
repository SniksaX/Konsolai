package turn

// WEB-25 Track T: independent verification of the G2(a) remote gate for the FAST
// role. G's allow_remote_test.go proves the main-model path end to end; this file
// pins the same consent on the fast model, which has its own client and its own
// applyRemotePolicyConsent call:
//
//   - a non-interactive run without --allow-remote refuses on the fast client
//     before any provider request and names the flag and the host;
//   - privacy.allow_remote=false wins over the flag on the fast client too;
//   - with --allow-remote the fast call proceeds.
//
// The fast client dials a loopback scripted listener while the profile classifies
// its endpoint as remote (0.0.0.0), so no real remote host or key is involved.

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// w25FastGateFixture builds the fast client and a profile that classifies its
// endpoint as remote while the client dials the local scripted provider.
func w25FastGateFixture(t *testing.T, allowRemote bool) (*llm.Client, config.Profile, *testsupport.ScriptedProvider, string) {
	t.Helper()
	client, provider, endpoint := testsupport.NewProvider(t, allowRemoteTurnDecision, testsupport.ContentMessage("fast-ok"))
	u, err := url.Parse(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	remote := "http://0.0.0.0:" + u.Port() + "/v1"
	if !config.URLIsRemote(remote) {
		t.Fatalf("fast endpoint %q is not classified remote", remote)
	}
	prof := config.Builtin()
	prof.Name = "fast-remote-gate"
	// The main role stays local; only the fast role is remote.
	prof.SetMain("http://127.0.0.1:1/v1", "local-main", false)
	prof.Roles.Fast = "fast-model"
	prof.Models["fast-model"] = config.Model{Endpoint: remote, Model: "test"}
	prof.Privacy.AllowRemote = allowRemote
	prof.Database.URL = ""
	prof.RAG.Enabled = false
	return client, prof, provider, remote
}

// w25FastRefusal invokes one fast client call and returns the refusal text; the
// gate runs before the network, so a refusal never reaches the provider.
func w25FastRefusal(t *testing.T, client *llm.Client) error {
	t.Helper()
	_, _, err := client.Complete(context.Background(), []llm.Message{{Role: llm.RoleUser, Content: "hi"}}, nil, llm.ChatOptions{})
	return err
}

// TestW25FastRemoteNonInteractiveRefusesBeforeAnyRequest covers the fast role:
// no --allow-remote consent means a refusal that names the flag and the host,
// before the fast provider sees a request.
func TestW25FastRemoteNonInteractiveRefusesBeforeAnyRequest(t *testing.T) {
	client, prof, provider, remoteHost := w25FastGateFixture(t, true)
	rt := corestate.New(corestate.Options{RemoteInteractive: func() bool { return false }})
	config.SetRuntime(rt)
	t.Cleanup(func() { config.SetRuntime(nil) })
	applyRemotePolicyConsent(client, prof, "fast", prof.Roles.Fast, false, false, rt)

	err := w25FastRefusal(t, client)
	if err == nil {
		t.Fatal("the fast remote call ran without --allow-remote in a non-interactive run")
	}
	message := err.Error()
	for _, want := range []string{"--allow-remote", config.URLHost(remoteHost)} {
		if !strings.Contains(message, want) {
			t.Fatalf("fast refusal %q misses %q", message, want)
		}
	}
	if got := provider.Calls(); got != 0 {
		t.Fatalf("the refused fast client contacted the provider %d times", got)
	}
}

// TestW25FastRemoteAllowRemoteProceeds proves the flag is what unblocks the fast
// call: with it the fast client reaches the provider.
func TestW25FastRemoteAllowRemoteProceeds(t *testing.T) {
	client, prof, provider, _ := w25FastGateFixture(t, true)
	rt := corestate.New(corestate.Options{RemoteInteractive: func() bool { return false }})
	config.SetRuntime(rt)
	t.Cleanup(func() { config.SetRuntime(nil) })
	applyRemotePolicyConsent(client, prof, "fast", prof.Roles.Fast, false, true, rt)

	if err := w25FastRefusal(t, client); err != nil {
		t.Fatalf("the consented fast call was refused: %v", err)
	}
	if got := provider.Calls(); got == 0 {
		t.Fatal("the consented fast client never contacted the provider")
	}
}

// TestW25FastRemotePrivacyWinsOverFlag proves privacy.allow_remote=false wins on
// the fast client too: the flag cannot override the configured privacy refusal.
func TestW25FastRemotePrivacyWinsOverFlag(t *testing.T) {
	client, prof, provider, _ := w25FastGateFixture(t, false)
	rt := corestate.New(corestate.Options{RemoteInteractive: func() bool { return false }})
	config.SetRuntime(rt)
	t.Cleanup(func() { config.SetRuntime(nil) })
	applyRemotePolicyConsent(client, prof, "fast", prof.Roles.Fast, false, true, rt)

	err := w25FastRefusal(t, client)
	if err == nil {
		t.Fatal("privacy.allow_remote=false did not stop the fast remote call")
	}
	if !strings.Contains(err.Error(), "privacy.allow_remote") {
		t.Fatalf("fast refusal %q misses privacy.allow_remote", err)
	}
	if got := provider.Calls(); got != 0 {
		t.Fatalf("the privacy-refused fast client contacted the provider %d times", got)
	}
}
