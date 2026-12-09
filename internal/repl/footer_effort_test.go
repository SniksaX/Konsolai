package repl

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/turn"
)

// TestFooterShowsEffort: a low or max preset shows in the footer; medium
// (the default) leaves the footer exactly as before.
func TestFooterShowsEffort(t *testing.T) {
	t.Setenv("COLUMNS", "120")
	base := footerInfo{Cwd: "/tmp/x", Model: "org/m", Routing: "main"}
	plain := footerPlain(base)
	for _, e := range []string{"", "medium"} {
		f := base
		f.Effort = e
		if got := footerPlain(f); got != plain {
			t.Fatalf("effort %q changed the footer:\n%q\n%q", e, got, plain)
		}
	}
	for _, e := range []string{"low", "max"} {
		f := base
		f.Effort = e
		if got := footerPlain(f); !strings.Contains(got, "effort "+e) {
			t.Fatalf("effort %s missing: %q", e, got)
		}
	}
}

// TestSessionFooterReadsTheRunnerEffort: the footer shows the preset the next
// turn will use (/effort, else /set effort).
func TestSessionFooterReadsTheRunnerEffort(t *testing.T) {
	t.Setenv("COLUMNS", "120")
	r := &turn.Runner{}
	_ = r.SetSessionEffort("low")
	if got := footerEffort(Config{Runner: r}); got != "low" {
		t.Fatalf("footer effort %q", got)
	}
	_ = r.SetNextEffort("max")
	if got := footerEffort(Config{Runner: r}); got != "max" {
		t.Fatalf("footer effort %q after /effort max", got)
	}
}
