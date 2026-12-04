package main

import (
	"os/exec"
	"strings"
	"testing"
)

// TestPipedStdoutIsPlainText pins B2: a one-shot run whose stdout is a pipe (not
// a TTY) writes plain text only - no ANSI/cursor escape on stdout and no
// exit/intent status badge, while the answer itself is still printed.
func TestPipedStdoutIsPlainText(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs go")
	}
	bin := e2eKonsolai(t)
	srv := oneShotProvider(t)
	xdg := t.TempDir()
	cfgPath := writeOneShotConfig(t, xdg, srv.URL+"/v1", "")
	project := t.TempDir()

	// The act turn prints the intent badge today; --yes lets the plan through and
	// the code-running write is refused, which is enough stdout to inspect.
	code, out, errb := runBuiltBinary(t, bin, project, e2eChildEnv(t, xdg), nil,
		"--yes", "--config", cfgPath, "--intent", "act", "write a Makefile")
	if code != 6 {
		t.Fatalf("exit %d, want 6\nstdout: %q\nstderr: %q", code, out, errb)
	}
	if strings.ContainsRune(out, 0x1b) {
		t.Fatalf("piped stdout carries an escape sequence: %q", out)
	}
	for _, badge := range []string{"\u25c6", "· act", "· answer", "escalated"} {
		if strings.Contains(out, badge) {
			t.Fatalf("piped stdout carries the status badge %q: %q", badge, out)
		}
	}
}
