package repo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBigCode(t *testing.T) {
	const limit = 1000
	small, big := strings.Repeat("x", 600), strings.Repeat("x", 1100)
	for name, c := range map[string]struct {
		files     map[string]string
		walk, git bool // with git only the files that it tracks count
	}{
		"small":          {map[string]string{"main.go": small, "README.md": big}, false, false},
		"together":       {map[string]string{"a.go": small, "b/c.ts": small}, true, true},
		"just the limit": {map[string]string{"a.py": strings.Repeat("x", limit)}, false, false},
		"no source": {map[string]string{"package-lock.json": big, "go.sum": big, "data.csv": big, "logo.svg": big, "app.min.js": big,
			"yarn.lock": big, "photo.png": big}, false, false},
		"packages and output": {map[string]string{"node_modules/a/i.js": big, "web/dist/app.js": big, "vendor/x/x.go": big}, false, false},
		"not tracked":         {map[string]string{"untracked.go": big}, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			dir, outside := t.TempDir(), t.TempDir()
			write := func(root, rel, text string) {
				t.Helper()
				path := filepath.Join(root, rel)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for rel, text := range c.files {
				write(dir, rel, text)
			}
			// Links never count, not even those that git tracks.
			write(outside, "far.go", big)
			for link, to := range map[string]string{"far.go": filepath.Join(outside, "far.go"), "far": outside} {
				if err := os.Symlink(to, filepath.Join(dir, link)); err != nil {
					t.Fatal(err)
				}
			}
			check := func(want bool) {
				t.Helper()
				got, err := BigCode(context.Background(), dir, limit)
				if err != nil || got != want {
					t.Errorf("big %v (%v), want %v", got, err, want)
				}
			}
			check(c.walk)
			for _, args := range [][]string{{"init", "-q"}, {"add", "-f", "."}, {"rm", "-q", "--cached", "--ignore-unmatch", "untracked.go"}} {
				if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v %s", args, err, out)
				}
			}
			check(c.git)
		})
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, err := BigCode(ctx, t.TempDir(), limit); err == nil {
		t.Error("a stopped count gave an answer")
	}
}
