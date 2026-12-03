package main

// WEB-30 T3: the TUI shows one clear status-bar line when the store guard
// disables persistence at runtime.

import (
	"strings"
	"testing"
)

func TestW30StoreDisabledStatusLine(t *testing.T) {
	line := storeDisabledStatusLine("memory disabled after a store error: disk is full")
	if line != "store disabled: memory disabled after a store error: disk is full · see trace log" {
		t.Fatalf("line %q", line)
	}
	if empty := storeDisabledStatusLine("   "); !strings.Contains(empty, "store error") || !strings.Contains(empty, "see trace log") {
		t.Fatalf("empty reason line %q", empty)
	}
}
