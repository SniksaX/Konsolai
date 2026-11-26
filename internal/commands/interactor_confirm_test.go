package commands

import (
	"context"
	"errors"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/interaction/fake"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// scriptedLegacyConf is a legacy terminal confirmer for the adapter tests.
type scriptedLegacyConf struct {
	d       ui.Decision
	err     error
	calls   int
	summary string
	preview string
}

func (c *scriptedLegacyConf) Confirm(summary, preview string) (ui.Decision, string, error) {
	c.calls++
	c.summary, c.preview = summary, preview
	return c.d, "because", c.err
}

func (c *scriptedLegacyConf) ConfirmForced(summary, preview string) (ui.Decision, string, error) {
	return c.Confirm(summary, preview)
}

func TestConfirmPortPrefersInteractor(t *testing.T) {
	f := fake.New(interaction.Answer{Choice: interaction.ChoiceApprove})
	legacy := &scriptedLegacyConf{d: ui.Reject}
	port := confirmPort(&Env{Interactor: f, Confirm: legacy})
	if port != f {
		t.Fatalf("confirmPort returned %T, want the typed interactor", port)
	}
	d, err := askConfirm(context.Background(), port, interaction.RunConfirmQuestion("run", "cmd"))
	if err != nil || d != interaction.Approve {
		t.Fatalf("decision %v err %v", d, err)
	}
	if legacy.calls != 0 {
		t.Fatalf("the legacy confirmer was called %d times", legacy.calls)
	}
}

func TestLegacyConfirmerMapsDecisions(t *testing.T) {
	cases := []struct {
		legacy ui.Decision
		want   interaction.Decision
	}{
		{ui.Approve, interaction.Approve},
		{ui.ApproveAll, interaction.ApproveAll},
		{ui.Reject, interaction.Reject},
		{ui.Quit, interaction.Quit},
	}
	for _, tc := range cases {
		conf := &scriptedLegacyConf{d: tc.legacy}
		d, err := askConfirm(context.Background(), confirmPort(&Env{Confirm: conf}),
			interaction.RunConfirmQuestion("run block", "echo a"))
		if err != nil || d != tc.want {
			t.Fatalf("%v: decision %v err %v", tc.legacy, d, err)
		}
		if conf.calls != 1 || conf.summary != "run block" || conf.preview != "echo a" {
			t.Fatalf("%v: calls %d summary %q preview %q", tc.legacy, conf.calls, conf.summary, conf.preview)
		}
	}
}

func TestLegacyConfirmerPortIgnoresInteractor(t *testing.T) {
	f := fake.New(interaction.Answer{Choice: interaction.ChoiceApprove})
	if port := legacyConfirmerPort(&Env{Interactor: f}); port != nil {
		t.Fatal("/index must keep its no-prompt path when only the typed interactor exists")
	}
	legacy := &scriptedLegacyConf{d: ui.Approve}
	if port := legacyConfirmerPort(&Env{Interactor: f, Confirm: legacy}); port == nil {
		t.Fatal("an installed legacy confirmer must still prompt")
	}
	if port := legacyConfirmerPort(nil); port != nil {
		t.Fatal("a nil env has no confirmation port")
	}
}

func TestAskConfirmResetsApproveAllScope(t *testing.T) {
	f := fake.New(interaction.Answer{Choice: interaction.ChoiceApprove})
	if _, err := askConfirm(context.Background(), f, interaction.SetConfirmQuestion("reset?")); err != nil {
		t.Fatal(err)
	}
	if f.Resets() != 1 {
		t.Fatalf("resets %d, want one per invocation", f.Resets())
	}
}

func TestAskConfirmReturnsPortError(t *testing.T) {
	boom := errors.New("no tty")
	f := fake.NewSteps(fake.Step{Error: boom})
	if _, err := askConfirm(context.Background(), f, interaction.IndexConfirmQuestion("index?")); !errors.Is(err, boom) {
		t.Fatalf("error %v", err)
	}
	conf := &scriptedLegacyConf{d: ui.Approve, err: errors.New("legacy boom")}
	if _, err := askConfirm(context.Background(), confirmPort(&Env{Confirm: conf}),
		interaction.SetConfirmQuestion("reset?")); err == nil || err.Error() != "legacy boom" {
		t.Fatalf("legacy error %v", err)
	}
}

func TestTerminalConfirmPortIsAFreshTerminalAdapter(t *testing.T) {
	port := terminalConfirmPort()
	if port == nil {
		t.Fatal("the terminal fallback must exist")
	}
	if _, ok := port.(*ui.Interactor); !ok {
		t.Fatalf("want *ui.Interactor, got %T", port)
	}
}
