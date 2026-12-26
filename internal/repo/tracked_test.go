package repo

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	_ "github.com/SniksaX/Konsolai/internal/testsupport/gitenv" // git stays in the folders of the tests
)

func TestTracked(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	git := func(dir string, args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=a", "-c", "user.email=a@example.test"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	put := func(p, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	check := func(what, root, want string) {
		t.Helper()
		var got []string
		all := Tracked(context.Background(), root, []string{"vendor", ":!vendor", "node_modules", "web/vendor"})
		for _, d := range slices.Sorted(maps.Keys(all)) {
			if all[d] {
				got = append(got, d)
			}
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%s: %q, want %q", what, s, want)
		}
	}
	dir := t.TempDir()
	for _, p := range []string{"vendor/a.go", "web/vendor/b.go", "node_modules/x.js"} {
		put(filepath.Join(dir, p), "x\n")
	}
	check("no git", dir, "")
	git(dir, "init", "-q")
	check("nothing added", dir, "")
	git(dir, "add", "vendor", "web")
	check("added", dir, "vendor web/vendor")
	check("a project below the repository", filepath.Join(dir, "web"), "vendor")
	git(dir, "commit", "-q", "-m", "x")
	other := filepath.Join(t.TempDir(), "tree")
	git(dir, "worktree", "add", "-q", other)
	check("another work tree", other, "vendor web/vendor")

	// A setting of the repository starts nothing, and variables do not lead to
	// another one.
	ran := filepath.Join(t.TempDir(), "ran")
	put(filepath.Join(dir, "hook"), "#!/bin/sh\ntouch "+ran+"\n")
	git(dir, "config", "core.fsmonitor", filepath.Join(dir, "hook"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(dir, "none"))
	check("with a monitor", dir, "vendor web/vendor")
	if _, err := os.Stat(ran); err == nil {
		t.Error("the monitor ran")
	}
	put(filepath.Join(dir, ".git", "index"), "broken")
	check("git cannot answer", dir, ":!vendor node_modules vendor web/vendor")
}
