package main

import (
	"os"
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
