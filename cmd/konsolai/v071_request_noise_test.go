package main

import (
	"errors"
	"testing"
)

// 0.7.1 A14: a one-shot request made only of terminal control sequences is
// refused like an empty request; it never reaches the model.
func TestV071EscapeOnlyRequestIsRefused(t *testing.T) {
	for _, arg := range []string{"\x1b]633;A\x07", "\x1b[200~\x1b[201~", " \x1b[0m "} {
		if _, err := parseArgs([]string{arg}); !errors.Is(err, errRequest) {
			t.Errorf("parseArgs(%q) error %v, want the request error", arg, err)
		}
	}
	inv, err := parseArgs([]string{"\x1b[1mexplain retry\x1b[0m"})
	if err != nil || inv.Request != "explain retry" {
		t.Fatalf("request with styling: %+v %v", inv, err)
	}
}
