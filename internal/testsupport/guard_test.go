package testsupport_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestOnlyTestsImport keeps the harness out of production binaries.
func TestOnlyTestsImport(t *testing.T) {
	root := filepath.Join("..", "..")
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		if strings.Contains(string(b), "internal/testsupport") {
			t.Errorf("%s imports internal/testsupport", path)
		}
		return nil
	})
}
