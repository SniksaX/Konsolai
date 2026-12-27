//go:build !race

package grow

import (
	"os"
	"testing"
)

// Program is the path of the program: the test binary itself.
func Program(t testing.TB) string {
	t.Helper()
	p, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return p
}
