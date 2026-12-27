package grow

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// Copy puts the program into a folder, for a command that sees only that.
func Copy(t testing.TB, dir string) {
	t.Helper()
	from, err := os.Open(Program(t))
	if err != nil {
		t.Fatal(err)
	}
	defer from.Close()
	to, err := os.OpenFile(filepath.Join(dir, "grow"), os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(to, from); err != nil {
		t.Fatal(err)
	}
	if err := to.Close(); err != nil {
		t.Fatal(err)
	}
}
