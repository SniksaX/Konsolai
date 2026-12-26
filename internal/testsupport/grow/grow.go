// Package grow makes a test binary also a program that takes memory without end,
// for the tests of the memory limit. It grows in small steps, and ends by itself
// long before it could hurt.
package grow

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"
)

const (
	// MB is the variable that starts the program, with the size at which it ends.
	MB = "GROW_MB"
	// Hold is the variable that lets it keep that memory for a while instead.
	Hold = "GROW_HOLD"
	// Full is what it prints then.
	Full = "full\n"
	// NotStopped is its exit code when nothing stopped it.
	NotStopped = 3

	most = 200
)

func init() {
	size, _ := strconv.Atoi(os.Getenv(MB))
	if size <= 0 {
		return
	}
	const step = 2 << 20
	var kept [][]byte
	for n := 0; n < min(size, most)<<20; n += step {
		b := make([]byte, step)
		for i := 0; i < step; i += 4096 {
			b[i] = 1
		}
		kept = append(kept, b)
		time.Sleep(4 * time.Millisecond)
	}
	if os.Getenv(Hold) != "" {
		fmt.Print(Full)
		time.Sleep(time.Minute)
	}
	runtime.KeepAlive(kept)
	os.Exit(NotStopped)
}

// Program is the path of the program.
func Program(t testing.TB) string {
	t.Helper()
	p, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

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
