//go:build race

package grow

import (
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

//go:embed grow.go
var source string

// environ is the environment before a test changes it. go finds its caches there.
var environ = os.Environ()

// Program is the path of the program. The race detector takes more memory than
// the limits of the tests, so this one is built without it.
func Program(t testing.TB) string {
	t.Helper()
	data, err := build()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "grow")
	if err := os.WriteFile(p, data, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// build makes the program once for each test binary.
var build = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "grow")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	program := strings.Replace(source, "\npackage grow\n", "\npackage main\n", 1) + "\nfunc main() {}\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(program), 0o600); err != nil {
		return nil, err
	}
	p := filepath.Join(dir, "grow")
	cmd := exec.Command("go", "build", "-race=false", "-o", p, "main.go")
	cmd.Dir, cmd.Env = dir, append(environ, "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("build the program that grows: %w\n%s", err, out)
	}
	return os.ReadFile(p)
})
