package sandbox

import (
	"context"
	"testing"
)

// These list the changes after an install: 10000 files that git ignores, in
// 1000 folders. Changed runs after every command, so it must stay below 100 ms.
func BenchmarkLeftovers(b *testing.B) {
	benchInstall(b, func(l *layer) error { _, _, err := l.Leftovers(context.Background()); return err })
}

func BenchmarkChanged(b *testing.B) {
	benchInstall(b, func(l *layer) error { _, err := l.Changed(context.Background()); return err })
}

func benchInstall(b *testing.B, list func(*layer) error) {
	e := testEngine(b, methodOverlay)
	x := newBox(b, e, map[string]string{".gitignore": "node_modules/\n", "a.go": "a\n"})
	x.run("git init -q . ; for i in $(seq 1000); do mkdir -p node_modules/p$i/lib; for j in 0 1 2 3 4 5 6 7 8 9; do echo $i$j > node_modules/p$i/lib/$j.js; done; done; echo b > a.go")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := list(x.l); err != nil {
			b.Fatal(err)
		}
	}
}
