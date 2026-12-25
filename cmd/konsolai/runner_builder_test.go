package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEntriesUseTheRunnerBuilder keeps the one-shot/REPL and web entry points on
// the shared app.NewRunner constructor.
func TestEntriesUseTheRunnerBuilder(t *testing.T) {
	for _, file := range []string{"main.go", "web_core.go"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "app.NewRunner(") && !strings.Contains(string(b), "app.WebStarter(") {
			t.Fatalf("%s does not build its runner through app.NewRunner", file)
		}
	}
}

// TestEntriesPassTheSandbox: without an engine the model's shell commands run
// on the host and nothing says so.
func TestEntriesPassTheSandbox(t *testing.T) {
	for file, want := range map[string][]string{
		"main.go":    {"engine := sandbox.New(", "Sandbox:     engine,", "env.Sandbox = sandboxInfo", "sandboxInfo.Notice("},
		"web_cmd.go": {"engine := sandbox.New(", "Sandbox: engine,", "Sandbox: sandboxInfo,", "Sandbox:   sandboxInfo.Label,", "SandboxOn: sandboxInfo.On,"},
		// One set of options starts turns and agent follow-ups.
		"web_core.go": {"app.WebStarter(o)", "app.AgentStarter(o)"},
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(string(b), w) {
				t.Errorf("%s misses %q", file, w)
			}
		}
		if n := strings.Count(string(b), "sandbox.New("); n > 1 {
			t.Errorf("%s creates %d engines, want one per process", file, n)
		}
	}
	// No other entry builds a runner around these.
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if file != "main.go" && !strings.HasSuffix(file, "_test.go") && strings.Contains(string(b), "app.RunnerOptions{") {
			t.Errorf("%s builds a runner: pass it the engine and add it here", file)
		}
	}
}
