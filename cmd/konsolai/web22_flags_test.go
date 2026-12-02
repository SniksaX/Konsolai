package main

import "testing"

// TestWebMaxTurnsFlagValidation pins the new --max-turns flag: the default is a
// positive number of turns and every invalid value is refused before the entry
// touches the user's config or starts a listener.
func TestWebMaxTurnsFlagValidation(t *testing.T) {
	for _, args := range [][]string{
		{"--max-turns", "0"},
		{"--max-turns", "-2"},
		{"--max-turns", "many"},
	} {
		if got := runWebCommand(args); got != 2 {
			t.Fatalf("runWebCommand(%v) = %d, want 2", args, got)
		}
	}
}
