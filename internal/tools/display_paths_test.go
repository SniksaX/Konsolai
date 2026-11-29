package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
)

func displayGuard(t *testing.T) (*safety.Guard, string, string) {
	t.Helper()
	parent := t.TempDir()
	root := filepath.Join(parent, "repo")
	sibling := filepath.Join(parent, "sibling")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sibling, 0o755); err != nil {
		t.Fatal(err)
	}
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	return g, root, sibling
}

func TestDisplayPathKeepsAllowedAndShowsEscapes(t *testing.T) {
	g, root, sibling := displayGuard(t)
	if got := displayPath(g, "src/a.txt"); got != "src/a.txt" {
		t.Fatalf("in-root path changed to %q", got)
	}
	if got := displayPath(g, "dist"); got != "dist" {
		t.Fatalf("in-root command target changed to %q", got)
	}
	want := safety.ResolvePhysical(filepath.Join(sibling, "package.json"))
	got := displayPath(g, "../sibling/package.json")
	if got != want || !filepath.IsAbs(got) {
		t.Fatalf("outside path %q want %q", got, want)
	}
	// A named root is allowed: its relative form keeps the historical bytes.
	g.AllowRoots([]string{sibling})
	if got := displayPath(g, "../sibling/package.json"); got != "../sibling/package.json" {
		t.Fatalf("named-root path changed to %q", got)
	}
	// The repo root itself is always kept as written.
	if got := displayPath(g, filepath.Join(root, "a.txt")); got != filepath.Join(root, "a.txt") {
		t.Fatalf("absolute in-root path changed to %q", got)
	}
}

func TestDisplayCommandDestructiveTargets(t *testing.T) {
	g, _, sibling := displayGuard(t)
	in := []string{
		"rm -rf dist",
		"rm -rf ./node_modules",
		"mv a.txt b.txt",
		"truncate -s 0 src/a.txt",
		"sed -i 's/a/b/' src/a.txt",
	}
	for _, cmd := range in {
		if got := displayCommandPaths(g, cmd); got != cmd {
			t.Fatalf("in-root command changed: %q -> %q", cmd, got)
		}
	}
	target := safety.ResolvePhysical(filepath.Join(sibling, "package.json"))
	out := []struct {
		cmd  string
		want string
	}{
		{"rm -rf ../sibling/package.json", target},
		{"mv old ../sibling/package.json", target},
		{"truncate -s 0 ../sibling/package.json", target},
		{"sed -i 's/a/b/' ../sibling/package.json", target},
	}
	for _, tc := range out {
		got := displayCommandPaths(g, tc.cmd)
		if !strings.Contains(got, tc.want) || !filepath.IsAbs(tc.want) {
			t.Fatalf("outside command %q -> %q want absolute %q", tc.cmd, got, tc.want)
		}
	}
}
