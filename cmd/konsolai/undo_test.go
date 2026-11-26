package main

import (
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

func TestShouldForceRestore(t *testing.T) {
	askRestore = func(interaction.Interactor) (bool, error) { return true, nil }
	t.Cleanup(func() { askRestore = confirmRestoreAnyway })
	ok, err := shouldForceRestore(false, nil)
	if err != nil || !ok {
		t.Fatalf("restore %v %v", ok, err)
	}
	ok, err = shouldForceRestore(true, nil)
	if err != nil || ok {
		t.Fatalf("--yes skips %v %v", ok, err)
	}
	askRestore = func(interaction.Interactor) (bool, error) { return false, nil }
	ok, err = shouldForceRestore(false, nil)
	if err != nil || ok {
		t.Fatalf("skip %v %v", ok, err)
	}
}
