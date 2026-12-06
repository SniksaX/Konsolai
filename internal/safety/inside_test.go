package safety

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckReadInside(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	g, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"ls src", "cat ./src/a.go", "grep -rn main src/", "git log --oneline", "wc -l " + filepath.Join(root, "src")} {
		if err := g.CheckReadInside(cmd, ""); err != nil {
			t.Errorf("%q refused: %v", cmd, err)
		}
	}
	for _, cmd := range []string{"cat /etc/hostname", "ls ..", "cat ../other/x", "ls ~/", "head src/a.go && cat /etc/passwd"} {
		if err := g.CheckReadInside(cmd, ""); !errors.Is(err, ErrOutsideRoot) {
			t.Errorf("%q allowed: %v", cmd, err)
		}
	}
}
