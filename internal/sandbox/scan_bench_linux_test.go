package sandbox

import (
	"context"
	"testing"
)

// BenchmarkLeftovers lists the changes after an install: 10000 files that git
// ignores, in 1000 folders.
func BenchmarkLeftovers(b *testing.B) {
	e := testEngine(b, methodOverlay)
	x := newBox(b, e, map[string]string{".gitignore": "node_modules/\n", "a.go": "a\n"})
	x.run("git init -q . ; for i in $(seq 1000); do mkdir -p node_modules/p$i/lib; for j in 0 1 2 3 4 5 6 7 8 9; do echo $i$j > node_modules/p$i/lib/$j.js; done; done; echo b > a.go")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := x.l.Leftovers(context.Background()); err != nil {
			b.Fatal(err)
		}
	}
}
