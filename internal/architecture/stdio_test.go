package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// directStdioViolations returns the core -> direct stdio pairs found in
// non-test files: a call to fmt.Print/Printf/Println, or any use of
// os.Stdout/os.Stderr/os.Stdin.
func directStdioViolations(t *testing.T) []string {
	t.Helper()
	root := repoRoot(t)
	fmtCalls := map[string]bool{"Print": true, "Printf": true, "Println": true}
	osVars := map[string]bool{"Stdout": true, "Stderr": true, "Stdin": true}
	seen := map[string]bool{}
	for _, pkg := range corePackages {
		dir := filepath.Join(root, "internal", pkg)
		fset := token.NewFileSet()
		parsed, err := parser.ParseDir(fset, dir, func(info os.FileInfo) bool {
			return !strings.HasSuffix(info.Name(), "_test.go")
		}, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", dir, err)
		}
		for _, p := range parsed {
			for _, file := range p.Files {
				ast.Inspect(file, func(n ast.Node) bool {
					switch node := n.(type) {
					case *ast.CallExpr:
						sel, ok := node.Fun.(*ast.SelectorExpr)
						if !ok {
							return true
						}
						id, ok := sel.X.(*ast.Ident)
						if ok && id.Name == "fmt" && fmtCalls[sel.Sel.Name] {
							seen[pkg+" -> fmt."+sel.Sel.Name] = true
						}
					case *ast.SelectorExpr:
						id, ok := node.X.(*ast.Ident)
						if ok && id.Name == "os" && osVars[node.Sel.Name] {
							seen[pkg+" -> os."+node.Sel.Name] = true
						}
					}
					return true
				})
			}
		}
	}
	out := make([]string, 0, len(seen))
	for pair := range seen {
		out = append(out, pair)
	}
	sort.Strings(out)
	return out
}

// TestCoreUsesNoDirectStdioInNonTestFiles pins the core's direct terminal I/O.
// The allowlist only shrinks: a new pair fails, and an entry that no longer
// occurs must be deleted from the data file. Frontends pass an io.Writer and an
// interaction port instead of letting the core touch the process streams.
func TestCoreUsesNoDirectStdioInNonTestFiles(t *testing.T) {
	actual := directStdioViolations(t)
	allowed := readAllowlist(t, filepath.Join("allowlists", "stdio_allowlist.txt"))
	known, added, stale := allowlistDiff(t, actual, allowed)
	t.Logf("core direct stdio: %d total, %d allowlisted, %d new, %d stale", len(actual), len(known), len(added), len(stale))
	for _, pair := range added {
		t.Errorf("new direct stdio in a core package: %q; take an io.Writer or an interaction port", pair)
	}
	for _, pair := range stale {
		t.Errorf("allowlist entry %q no longer occurs; delete it", pair)
	}
	if t.Failed() {
		t.Logf("current direct stdio: %v", actual)
	}
}
