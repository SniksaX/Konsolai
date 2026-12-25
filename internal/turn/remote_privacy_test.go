package turn

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// The C1 privacy rule at the one-shot/terminal gate: the remote-model
// confirmation only proceeds on an explicit y answer. Approve-all state (the
// terminal /yes predicate or a configured all_safe mode) and the --yes flag
// cannot answer it silently.

// privacyInteractor returns the real terminal interactor with an auto-approve
// predicate and a line reader that records the prompts it saw and answers n.
func privacyInteractor(t *testing.T, autoApprove bool) (*ui.Interactor, *[]string) {
	t.Helper()
	prompts := &[]string{}
	in := ui.NewInteractor(ui.InteractorOptions{
		AutoApprove: func() bool { return autoApprove },
		LineReader: func(_ context.Context, prompt string) (string, error) {
			*prompts = append(*prompts, prompt)
			return "n", nil
		},
	})
	return in, prompts
}

// privacyRemoteProfile points the main role at a remote host so the gate runs.
func privacyRemoteProfile() config.Config {
	p := config.Builtin()
	p.Models["rm"] = config.Model{Endpoint: "http://203.0.113.9/v1", Model: "m"}
	p.Roles.Main = "rm"
	p.Privacy.AllowRemote = true
	return p
}

// installPrivacyRuntime wires the terminal interactor as the one-shot remote
// prompt hook, exactly like the one-shot entry does for a TTY.
func installPrivacyRuntime(t *testing.T, in *ui.Interactor, interactive bool) {
	t.Helper()
	ctx := context.Background()
	rt := corestate.New(corestate.Options{
		RemotePrompt: func(host string) (bool, error) { return in.AskRemote(ctx, host, false) },
		RemoteInteractive: func() bool {
			return interactive
		},
	})
	config.SetRuntime(rt)
	t.Cleanup(func() { config.SetRuntime(nil) })
}

// TestOneShotRemoteConfirmNeverAutoAnsweredByApproveAll drives the real one-shot
// gate: even with the terminal interactor's approve-all predicate on (the
// terminal /yes state or a configured all_safe mode), the remote gate asks the
// explicit question and a no declines.
func TestOneShotRemoteConfirmNeverAutoAnsweredByApproveAll(t *testing.T) {
	for _, name := range []string{"approve-all", "all_safe"} {
		t.Run(name, func(t *testing.T) {
			in, prompts := privacyInteractor(t, true)
			installPrivacyRuntime(t, in, true)
			err := privacyRemoteProfile().RemoteCallPolicy("main", "rm", false)()
			if err == nil || !strings.Contains(err.Error(), "declined") {
				t.Fatalf("remote gate err %v, want a decline", err)
			}
			if len(*prompts) != 1 || !strings.Contains((*prompts)[0], "this sends your prompts and file contents to 203.0.113.9") {
				t.Fatalf("prompts %v, want exactly the remote question", *prompts)
			}
		})
	}
}

// TestOneShotRemoteConfirmExplicitYesProceeds proves the explicit y path is
// unchanged: the user reads the question and accepts it.
func TestOneShotRemoteConfirmExplicitYesProceeds(t *testing.T) {
	prompts := []string{}
	in := ui.NewInteractor(ui.InteractorOptions{
		AutoApprove: func() bool { return true },
		LineReader: func(_ context.Context, prompt string) (string, error) {
			prompts = append(prompts, prompt)
			return "y", nil
		},
	})
	installPrivacyRuntime(t, in, true)
	if err := privacyRemoteProfile().RemoteCallPolicy("main", "rm", false)(); err != nil {
		t.Fatalf("explicit yes: %v", err)
	}
	if len(prompts) != 1 {
		t.Fatalf("prompts %v", prompts)
	}
}

// TestOneShotRemoteConfirmYesFlagStillNeedsTheAnswer proves --yes is approve-all
// memory, not an answer: on a TTY it still asks, and without a TTY it refuses
// instead of silently sending data to the remote host.
func TestOneShotRemoteConfirmYesFlagStillNeedsTheAnswer(t *testing.T) {
	t.Run("tty asks", func(t *testing.T) {
		in, prompts := privacyInteractor(t, false)
		installPrivacyRuntime(t, in, true)
		err := privacyRemoteProfile().RemoteCallPolicy("main", "rm", true)()
		if err == nil || !strings.Contains(err.Error(), "declined") {
			t.Fatalf("--yes on a TTY err %v, want the explicit decline", err)
		}
		if len(*prompts) != 1 {
			t.Fatalf("--yes on a TTY never asked: prompts %v", *prompts)
		}
	})
	t.Run("non-interactive refuses", func(t *testing.T) {
		in, prompts := privacyInteractor(t, true)
		installPrivacyRuntime(t, in, false)
		err := privacyRemoteProfile().RemoteCallPolicy("main", "rm", true)()
		if err == nil || !strings.Contains(err.Error(), "this run cannot read an answer (stdin is not a terminal)") {
			t.Fatalf("non-interactive --yes err %v, want a refusal", err)
		}
		if len(*prompts) != 0 {
			t.Fatalf("non-interactive --yes asked: %v", *prompts)
		}
	})
}

// TestOneShotRemoteConfirmPrivacySettingStillRefusesBeforeAsking keeps the
// configured privacy setting authoritative: allow_remote false refuses before
// any question, even with an explicit answer available.
func TestOneShotRemoteConfirmPrivacySettingStillRefusesBeforeAsking(t *testing.T) {
	in, prompts := privacyInteractor(t, true)
	installPrivacyRuntime(t, in, true)
	p := privacyRemoteProfile()
	p.Privacy.AllowRemote = false
	err := p.RemoteCallPolicy("main", "rm", false)()
	if err == nil || !strings.Contains(err.Error(), "privacy.allow_remote") {
		t.Fatalf("allow_remote false err %v", err)
	}
	if len(*prompts) != 0 {
		t.Fatalf("allow_remote false asked: %v", *prompts)
	}
}
