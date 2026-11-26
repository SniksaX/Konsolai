package commands

import (
	"context"
	"errors"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/interaction/fake"
	"github.com/SniksaX/Konsolai/internal/ui"
)

func TestConfirmPortReturnsTheInstalledInteractor(t *testing.T) {
	f := fake.New(interaction.Answer{Choice: interaction.ChoiceApprove})
	if port := confirmPort(&Env{Interactor: f}); port != f {
		t.Fatalf("confirmPort returned %T, want the typed interactor", port)
	}
	if port := confirmPort(&Env{}); port != nil {
		t.Fatal("an env without an interactor must have no port")
	}
	if port := confirmPort(nil); port != nil {
		t.Fatal("a nil env must have no port")
	}
	d, err := askConfirm(context.Background(), confirmPort(&Env{Interactor: f}),
		interaction.RunConfirmQuestion("run", "cmd"))
	if err != nil || d != interaction.Approve {
		t.Fatalf("decision %v err %v", d, err)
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
