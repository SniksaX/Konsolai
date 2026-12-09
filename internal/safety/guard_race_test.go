package safety

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
)

// TestGuardConcurrentAllowAndCheck: plan approvals, extra roots, a base move
// and deny lists change the guard while other goroutines resolve and check
// paths (run with -race). Every granted root is visible once its write ends.
func TestGuardConcurrentAllowAndCheck(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	g, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				g.AllowPlanFiles([]string{filepath.Join(outside, "w"+strconv.Itoa(w), "f"+strconv.Itoa(i)+".txt")})
				g.AllowRoots([]string{filepath.Join(outside, "r"+strconv.Itoa(w))})
				g.SetExtraDeny([]string{"/nope"}, []string{"forbidden-cmd"})
				if i%10 == 0 {
					_ = g.SetBase(sub)
					_ = g.SetBase(root)
				}
			}
		}(w)
	}
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				_, _ = g.ResolvePath("a.txt")
				_ = g.CheckCommandPaths("cat a.txt", "")
				_ = g.CheckCommand("ls")
				_ = g.InsideAllowed(filepath.Join(outside, "r0", "x"))
				_ = g.ExtraReadMatch("/nope")
				_ = g.Display("a.txt")
				_ = g.Base()
				_ = g.WithRoots(outside)
			}
		}()
	}
	wg.Wait()
	if !g.InsideAllowed(filepath.Join(outside, "r3", "x")) {
		t.Fatal("a root granted concurrently is missing")
	}
}
