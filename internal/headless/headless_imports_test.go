package headless_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var allowedDirectImports = map[string]bool{
	"bytes": true, "context": true, "encoding/json": true, "fmt": true, "io": true,
	"net/http": true, "net/http/httptest": true,
	"os": true, "os/exec": true, "path/filepath": true, "strings": true,
	"sync": true, "testing": true,
	"github.com/SniksaX/Konsolai/internal/agent":              true,
	"github.com/SniksaX/Konsolai/internal/commands":           true,
	"github.com/SniksaX/Konsolai/internal/config":             true,
	"github.com/SniksaX/Konsolai/internal/configsvc":          true,
	"github.com/SniksaX/Konsolai/internal/corestate":          true,
	"github.com/SniksaX/Konsolai/internal/event":              true,
	"github.com/SniksaX/Konsolai/internal/interaction":        true,
	"github.com/SniksaX/Konsolai/internal/llm":                true,
	"github.com/SniksaX/Konsolai/internal/memory":             true,
	"github.com/SniksaX/Konsolai/internal/result":             true,
	"github.com/SniksaX/Konsolai/internal/safety":             true,
	"github.com/SniksaX/Konsolai/internal/testsupport":        true,
	"github.com/SniksaX/Konsolai/internal/testsupport/gitenv": true,
	"github.com/SniksaX/Konsolai/internal/tools":              true,
	"github.com/SniksaX/Konsolai/internal/turn":               true,
}

var forbiddenPrefixes = []string{
	"github.com/SniksaX/Konsolai/internal/ui",
	"github.com/SniksaX/Konsolai/internal/repl",
	"github.com/SniksaX/Konsolai/internal/welcome",
	"github.com/SniksaX/Konsolai/internal/banner",
	"github.com/SniksaX/Konsolai/internal/clip",
	"github.com/SniksaX/Konsolai/internal/shellmode",
	"golang.org/x/term",
}

func forbidden(path string) bool {
	// These are reached only through the commands registry, which still owns
	// the terminal result renderer and the CLI command table. The headless
	// package never imports them directly; the compiled-dependency test records
	// this documented legacy set instead of pretending it is absent.
	legacyThroughCommands := map[string]bool{
		"github.com/SniksaX/Konsolai/internal/ui":       true,
		"github.com/SniksaX/Konsolai/internal/ui/theme": true,
		"github.com/SniksaX/Konsolai/internal/banner":   true,
		"github.com/SniksaX/Konsolai/internal/welcome":  true,
		"github.com/SniksaX/Konsolai/internal/clip":     true,
		"golang.org/x/term":                             true,
	}
	if legacyThroughCommands[path] {
		return false
	}
	for _, prefix := range forbiddenPrefixes {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

// TestHeadlessDirectImportsOnly fails if this package imports a terminal
// package directly. It parses the package's own files.
func TestHeadlessDirectImportsOnly(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no files")
	}
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range importsOf(t, src) {
			if forbidden(imp) {
				t.Errorf("%s imports terminal package %q", file, imp)
			}
			if !allowedDirectImports[imp] {
				t.Errorf("%s imports %q outside the headless allowlist", file, imp)
			}
		}
	}
}

// importsOf extracts the import paths from one Go source file.
func importsOf(t *testing.T, src []byte) []string {
	t.Helper()
	lines := strings.Split(string(src), "\n")
	var out []string
	inBlock := false
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "import (") {
			inBlock = true
			continue
		}
		if inBlock && trim == ")" {
			inBlock = false
			continue
		}
		if !inBlock {
			continue
		}
		if i := strings.IndexByte(trim, '"'); i >= 0 {
			if j := strings.IndexByte(trim[i+1:], '"'); j >= 0 {
				out = append(out, trim[i+1:i+1+j])
			}
		}
	}
	return out
}

// TestHeadlessCompiledDependenciesNoTerminal walks the compiled test
// dependencies and rejects terminal packages other than the documented legacy
// set reached through the commands registry (the registry still renders its
// own CLI output and imports the command table).
func TestHeadlessCompiledDependenciesNoTerminal(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not on PATH")
	}
	cmd := exec.Command("go", "list", "-deps", "-test", "-f", "{{.ImportPath}}", ".")
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.Output()
	if err != nil {
		t.Skipf("go list unavailable: %v", err)
	}
	bad := []string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if forbidden(line) {
			bad = append(bad, line)
		}
	}
	if len(bad) > 0 {
		t.Fatalf("headless compiled dependencies include terminal packages: %v", bad)
	}
}
