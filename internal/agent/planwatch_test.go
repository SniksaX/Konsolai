package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

func TestPlanWatch(t *testing.T) {
	put := func(t *testing.T, path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		files   []string
		do      func(t *testing.T, root string, w *PlanWatch)
		nothing bool
	}{
		"no files in the plan": {nil, nil, false},
		"nothing":              {[]string{"a.txt", "new.txt", "a.txt/below", "src/"}, nil, true},
		"a new file":           {[]string{"a.txt", "new.txt"}, func(t *testing.T, root string, _ *PlanWatch) { put(t, filepath.Join(root, "new.txt"), "") }, false},
		"below a folder":       {[]string{"src/"}, func(t *testing.T, root string, _ *PlanWatch) { put(t, filepath.Join(root, "src/new.go"), "x") }, false},
		"the mode": {[]string{"a.txt"}, func(t *testing.T, root string, _ *PlanWatch) {
			if err := os.Chmod(filepath.Join(root, "a.txt"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, false},
		"a pattern": {[]string{"src/*.go"}, nil, false}, // nobody knows
		"another file": {[]string{"a.txt"}, func(t *testing.T, root string, w *PlanWatch) {
			put(t, filepath.Join(root, "b.txt"), "x")
			w.changed(root, tools.FileChange{Path: "b.txt", AfterHash: sumOf([]byte("x"))})
		}, false},
		"another file, and back": {[]string{"a.txt"}, func(_ *testing.T, root string, w *PlanWatch) {
			w.changed(root, tools.FileChange{Path: "b.txt", AfterHash: sumOf([]byte("x"))})
			w.changed(root, tools.FileChange{Path: "b.txt", ExistedBefore: true, Before: []byte("x")})
		}, true},
		"a whole folder": {[]string{"a.txt"}, func(_ *testing.T, root string, w *PlanWatch) {
			w.changed(root, tools.FileChange{Path: "node_modules/"})
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			put(t, filepath.Join(root, "a.txt"), "one")
			put(t, filepath.Join(root, "src/a.go"), "x")
			guard, err := safety.New(root)
			if err != nil {
				t.Fatal(err)
			}
			w := &PlanWatch{}
			w.approved(guard, c.files)
			if c.do != nil {
				c.do(t, guard.Root(), w)
			}
			if got := w.Nothing(); got != c.nothing {
				t.Errorf("nothing changed: %v, want %v", got, c.nothing)
			}
		})
	}
	var none *PlanWatch
	none.changed("/", tools.FileChange{})
	if none.Nothing() {
		t.Error("a nil watch knows something")
	}
}
