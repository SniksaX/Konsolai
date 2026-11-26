package architecture

import (
	"bufio"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// corePackages are the packages that must stay frontend-agnostic. A frontend
// package may import them; they may not import a frontend.
var corePackages = []string{
	"agent",
	"turn",
	"tools",
	"safety",
	"config",
	"mcp",
	"llm",
	"store",
	"memory",
	"intent",
	"rag",
}

// forbiddenImport reports whether one import path is presentation or terminal
// code a core package must not depend on.
func forbiddenImport(module, importPath string) (string, bool) {
	internalPrefix := module + "/internal/"
	if strings.HasPrefix(importPath, internalPrefix) {
		rel := strings.TrimPrefix(importPath, internalPrefix)
		switch {
		case rel == "ui", strings.HasPrefix(rel, "ui/"):
			return rel, true
		case rel == "repl", rel == "welcome", rel == "banner", rel == "clip", rel == "shellmode":
			return rel, true
		}
		return "", false
	}
	if importPath == "golang.org/x/term" {
		return "golang.org/x/term", true
	}
	return "", false
}

// repoRoot walks up from this test file to the module root.
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func modulePath(t *testing.T) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(repoRoot(t), "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	t.Fatal("go.mod has no module line")
	return ""
}

// coreImportViolations returns the core -> presentation import pairs found in
// non-test files today.
func coreImportViolations(t *testing.T, module string) []string {
	t.Helper()
	root := repoRoot(t)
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
				for _, imp := range file.Imports {
					path, err := strconv.Unquote(imp.Path.Value)
					if err != nil {
						t.Fatalf("import %s: %v", imp.Path.Value, err)
					}
					target, ok := forbiddenImport(module, path)
					if !ok {
						continue
					}
					seen[pkg+" -> "+target] = true
				}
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

// allowlistEntry is one annotated allowlist row.
type allowlistEntry struct {
	Pair   string
	Reason string
}

// readAllowlist parses a "from -> to   # reason" data file. Every entry must
// carry a one-line reason, and a duplicate pair is a mistake.
func readAllowlist(t *testing.T, path string) []allowlistEntry {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open allowlist %s: %v", path, err)
	}
	defer file.Close()
	var out []allowlistEntry
	seen := map[string]bool{}
	scanner := bufio.NewScanner(file)
	line := 0
	for scanner.Scan() {
		line++
		text := strings.TrimSpace(scanner.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		pair, reason, ok := strings.Cut(text, "#")
		if !ok || strings.TrimSpace(reason) == "" {
			t.Fatalf("%s:%d: allowlist entry needs a one-line reason after #: %q", path, line, text)
		}
		pair = strings.TrimSpace(pair)
		from, to, ok := strings.Cut(pair, "->")
		if !ok || strings.TrimSpace(from) == "" || strings.TrimSpace(to) == "" {
			t.Fatalf("%s:%d: want \"from -> to\": %q", path, line, pair)
		}
		key := strings.TrimSpace(from) + " -> " + strings.TrimSpace(to)
		if seen[key] {
			t.Fatalf("%s:%d: duplicate allowlist entry %q", path, line, key)
		}
		seen[key] = true
		out = append(out, allowlistEntry{Pair: key, Reason: strings.TrimSpace(reason)})
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// allowlistDiff reports the allowlisted pairs and the two kinds of drift: a
// violation that is not allowlisted, and an allowlisted pair that no longer
// occurs (the allowlist must shrink when the code is fixed).
func allowlistDiff(t *testing.T, actual []string, allowed []allowlistEntry) (known []string, added []string, stale []string) {
	t.Helper()
	found := map[string]bool{}
	for _, pair := range actual {
		found[pair] = true
	}
	allowedSet := map[string]bool{}
	for _, entry := range allowed {
		allowedSet[entry.Pair] = true
		if found[entry.Pair] {
			known = append(known, entry.Pair)
		} else {
			stale = append(stale, entry.Pair)
		}
	}
	for _, pair := range actual {
		if !allowedSet[pair] {
			added = append(added, pair)
		}
	}
	sort.Strings(known)
	sort.Strings(added)
	sort.Strings(stale)
	return known, added, stale
}

// TestCoreImportsFrontendsOnlyThroughAllowlist pins the core -> presentation
// import graph. The allowlist only shrinks: a new edge fails, and an entry
// that no longer occurs must be deleted from the data file.
func TestCoreImportsFrontendsOnlyThroughAllowlist(t *testing.T) {
	module := modulePath(t)
	actual := coreImportViolations(t, module)
	allowed := readAllowlist(t, filepath.Join("allowlists", "import_allowlist.txt"))
	known, added, stale := allowlistDiff(t, actual, allowed)
	t.Logf("core -> frontend imports: %d total, %d allowlisted, %d new, %d stale", len(actual), len(known), len(added), len(stale))
	for _, pair := range added {
		t.Errorf("new core -> frontend import %q; pass a narrow port or remove it", pair)
	}
	for _, pair := range stale {
		t.Errorf("allowlist entry %q no longer occurs; delete it", pair)
	}
	if t.Failed() {
		t.Logf("current violations: %v", actual)
	}
}

// TestArchitectureAllowlistsAreNotStale fails when an allowlist data file gains
// a duplicate or loses its annotation; readAllowlist enforces that while both
// allowlist tests read each file.
func TestArchitectureAllowlistsAreNotStale(t *testing.T) {
	for _, name := range []string{"import_allowlist.txt", "stdio_allowlist.txt"} {
		entries := readAllowlist(t, filepath.Join("allowlists", name))
		t.Logf("%s: %d entries", name, len(entries))
		for _, entry := range entries {
			if strings.TrimSpace(entry.Reason) == "" {
				t.Errorf("%s: %q has no reason", name, entry.Pair)
			}
		}
	}
}
