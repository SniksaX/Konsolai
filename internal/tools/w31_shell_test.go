package tools

// WEB-31: the shell result carries a structured exit code and a first error
// line, for both readonly and mutating calls; output text never decides status.

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
)

func TestW31ShellStructuredExitCode(t *testing.T) {
	tool := shellToolFor(t)
	// A successful command whose output contains "fail"/"error" stays success.
	act, err := tool.Prepare(`{"cmd":"printf 'fail error\\n'; exit 0"}`)
	if err != nil {
		t.Fatal(err)
	}
	res, err := act.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("exit 0 with fail/error text marked failed: %q", res.Output)
	}
	if res.ExitCode == nil || *res.ExitCode != 0 {
		t.Fatalf("exit code %v, want 0", res.ExitCode)
	}
	if res.ErrorLine != "" {
		t.Fatalf("success error line %q", res.ErrorLine)
	}

	fail, err := shellToolFor(t).Prepare(`{"cmd":"printf 'boom-stderr\\n' >&2; exit 3"}`)
	if err != nil {
		t.Fatal(err)
	}
	failed, err := fail.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !failed.IsError || failed.ExitCode == nil || *failed.ExitCode != 3 {
		t.Fatalf("failed result %+v, want error with exit 3", failed)
	}
	if !strings.Contains(failed.ErrorLine, "boom-stderr") {
		t.Fatalf("error line %q, want the first stderr line", failed.ErrorLine)
	}
}

// The error line is masked before it is cut to its length.
func TestShellErrorLineIsMasked(t *testing.T) {
	key := "ghp_" + strings.Repeat("z9Q8", 9)
	for _, before := range []string{"", strings.Repeat("x", 185) + " "} {
		if got := shellErrorLine(before+key+"\nmore", "exit 1"); strings.Contains(got, "ghp_") || !strings.Contains(got, "[REDACTED") {
			t.Errorf("error line %q", got)
		}
	}
}

// The check that finish names is split as run_shell splits a command.
func TestCheckPlace(t *testing.T) {
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sub, err := g.ResolvePath("sub")
	if err != nil {
		t.Fatal(err)
	}
	for check, want := range map[string][2]string{
		"":                       {"", ""},
		" sh t.sh ":              {"sh t.sh", ""},
		"cd sub && sh t.sh":      {"sh t.sh", sub},
		"cd 'sub' ; sh t.sh":     {"sh t.sh", sub},
		"cd . && sh t.sh":        {"sh t.sh", g.Base()},
		"cd scratch && sh t.sh":  {"sh t.sh", boxScratch},
		"cd sub || sh t.sh":      {"cd sub || sh t.sh", ""},
		"cd ../out && sh t.sh":   {"sh t.sh", "../out"},
		"sh a.sh && cd x && y z": {"sh a.sh && cd x && y z", ""},
	} {
		if cmd, folder := CheckPlace(g, check); cmd != want[0] || folder != want[1] {
			t.Errorf("%q: %q in %q, want %q", check, cmd, folder, want)
		}
	}
}

func TestW31ReadonlyShellRecordsExitCode(t *testing.T) {
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tool, ok := NewRegistry(g, io.Discard, nil, nil, nil, Options{ReadOnlyShell: true}).Get("run_shell")
	if !ok {
		t.Fatal("missing run_shell")
	}
	act, err := tool.Prepare(`{"cmd":"go version"}`)
	if err != nil {
		t.Fatal(err)
	}
	if act.Kind() != ReadOnly {
		t.Fatalf("kind %s, want readonly", act.Kind())
	}
	res, err := act.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode == nil || *res.ExitCode != 0 {
		t.Fatalf("readonly exit code %v, want 0 recorded", res.ExitCode)
	}
}
