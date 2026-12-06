package commands

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
)

// A declined remote confirmation sticks for the process, /remote allow forgets
// it, the next remote call asks again, and an explicit yes lets the request go.
func TestRemoteAllowAfterDeclineAsksAgainAndAllows(t *testing.T) {
	config.ResetRemoteState()
	config.SetRemotePrompt(nil)
	config.SetRemoteInteractive(nil)
	t.Cleanup(func() {
		config.ResetRemoteState()
		config.SetRemotePrompt(nil)
		config.SetRemoteInteractive(nil)
	})
	config.SetRemoteInteractive(func() bool { return true })
	answers := []bool{false, true}
	prompts := 0
	config.SetRemotePrompt(func(host string) (bool, error) {
		if !strings.Contains(host, "203.0.113.9") {
			t.Errorf("prompt host %q", host)
		}
		a := answers[prompts]
		prompts++
		return a, nil
	})
	cfg := config.Builtin()
	cfg.Models["api"] = config.Model{Endpoint: "http://203.0.113.9/v1"}
	cfg.Roles.Main = "api"
	call := cfg.RemoteCallPolicy("main", "api", false)

	if err := call(); err == nil || !strings.Contains(err.Error(), "remote use declined") {
		t.Fatalf("first call after a no: %v", err)
	}
	if err := call(); err == nil || !strings.Contains(err.Error(), "declined for this process") {
		t.Fatalf("second call must stay refused: %v", err)
	}
	if prompts != 1 {
		t.Fatalf("a remembered decline asked again: %d prompts", prompts)
	}

	env, out, errb := testEnv(t)
	if code := runRemote(context.Background(), env, []string{"allow"}); code != 0 {
		t.Fatalf("/remote allow code %d %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "remote prompts are enabled again") {
		t.Fatalf("stdout %q", out.String())
	}

	if err := call(); err != nil {
		t.Fatalf("after /remote allow and a yes the request must go through: %v", err)
	}
	if prompts != 2 {
		t.Fatalf("want 2 prompts in total, got %d", prompts)
	}
	if err := call(); err != nil || prompts != 2 {
		t.Fatalf("an agreed answer is remembered: err %v prompts %d", err, prompts)
	}
}
