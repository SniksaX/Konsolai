package safety

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ancestorGuard(t *testing.T) (*Guard, string) {
	t.Helper()
	parent := t.TempDir()
	root := filepath.Join(parent, "repo")
	sibling := filepath.Join(parent, "named")
	for _, dir := range []string{root, sibling, filepath.Join(sibling, "src")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	g, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	g.AllowPlanFiles([]string{filepath.Join(sibling, "src", "a.ts")})
	return g, sibling
}

func TestAncestorOfApprovedRootExplainsTheGrant(t *testing.T) {
	g, sibling := ancestorGuard(t)
	_, err := g.ResolvePath(sibling)
	if err == nil {
		t.Fatalf("parent of the approved root must stay refused")
	}
	msg := err.Error()
	if !strings.Contains(msg, "parent of an approved root") || !strings.Contains(msg, filepath.Join(sibling, "src")) {
		t.Fatalf("refusal does not explain the approved root: %v", err)
	}
}

func TestNamedRootStillAllowsTheSamePath(t *testing.T) {
	g, sibling := ancestorGuard(t)
	g.AllowRoots([]string{sibling})
	if _, err := g.ResolvePath(sibling); err != nil {
		t.Fatalf("named root must be allowed: %v", err)
	}
}
